package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
)

const (
	queryTimeout      = 3 * time.Second
	defaultStaleAfter = 7 * 24 * time.Hour
)

var snapshotIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func RegisterQueryRoutes(mux *http.ServeMux, s *store.Store, staleAfter ...time.Duration) {
	threshold := defaultStaleAfter
	if len(staleAfter) > 0 && staleAfter[0] > 0 {
		threshold = staleAfter[0]
	}
	mux.HandleFunc("GET /api/v1/context", func(w http.ResponseWriter, r *http.Request) {
		writeContext(w, r, s, threshold)
	})

	mux.HandleFunc("GET /api/v1/catalog", func(w http.ResponseWriter, r *http.Request) {
		writeCatalog(w, r, s)
	})

	mux.HandleFunc("GET /api/v1/rooms/available", func(w http.ResponseWriter, r *http.Request) {
		q, ok := parseAvailableRoomsQuery(r.URL.RawQuery)
		if !ok {
			WriteError(w, InvalidArgument)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
		defer cancel()
		result, err := s.ListAvailableRooms(ctx, q)
		if err != nil {
			WriteError(w, queryErrorCode(err))
			return
		}
		if q.Page == 1 {
			recordCtx, recordCancel := context.WithTimeout(r.Context(), time.Second)
			err = s.RecordRoomQuery(recordCtx, store.RoomQueryEvent{
				SnapshotID: q.SnapshotID, Date: q.Date, CampusID: q.CampusID, BuildingID: q.BuildingID,
				StartBlock: q.StartBlock, EndBlock: q.EndBlock,
				ResultCount: result.Total, HasKeyword: q.Keyword != "",
			})
			recordCancel()
			if err != nil {
				slog.Warn("room query analytics write failed")
			}
		}
		type roomItem struct {
			store.AvailableRoom
			BuildingID string `json:"building_id"`
		}
		items := make([]roomItem, 0, len(result.Items))
		for _, room := range result.Items {
			items = append(items, roomItem{room, encodeBuildingID(q.CampusID, room.SourceBuildingID)})
		}
		WriteData(w, q.SnapshotID.String(), Page[roomItem]{
			Items: items, Page: q.Page, PageSize: q.PageSize, Total: result.Total,
		})
	})

	mux.HandleFunc("GET /api/v1/rooms/day", func(w http.ResponseWriter, r *http.Request) {
		writeRoomDay(w, r, s)
	})

	mux.HandleFunc("GET /api/v1/rooms/details", func(w http.ResponseWriter, r *http.Request) {
		writeRoomDetails(w, r, s)
	})

	mux.HandleFunc("GET /api/v1/screen", func(w http.ResponseWriter, r *http.Request) {
		writeScreenSummary(w, r, s)
	})
}

func writeContext(w http.ResponseWriter, r *http.Request, s *store.Store, staleAfter time.Duration) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	current, err := s.ReadCurrentSnapshot(ctx)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	if current.ID == "" {
		WriteData(w, "", struct {
			HasData bool `json:"has_data"`
		}{HasData: false})
		return
	}
	syncedAt := ""
	if !current.PublishedAt.IsZero() {
		syncedAt = current.PublishedAt.UTC().Format(time.RFC3339)
	}
	WriteData(w, current.ID, struct {
		HasData         bool   `json:"has_data"`
		SyncedAt        string `json:"synced_at,omitempty"`
		DetailsComplete bool   `json:"details_complete"`
		IsStale         bool   `json:"is_stale"`
	}{
		HasData:         true,
		SyncedAt:        syncedAt,
		DetailsComplete: current.DetailsComplete,
		IsStale:         isStale(current.PublishedAt, time.Now(), staleAfter),
	})
}

func isStale(publishedAt, now time.Time, staleAfter time.Duration) bool {
	if publishedAt.IsZero() {
		return false
	}
	return now.Sub(publishedAt) > staleAfter
}

func parseAvailableRoomsQuery(raw string) (store.AvailableRoomsQuery, bool) {
	q := store.AvailableRoomsQuery{Page: 1, PageSize: 20}
	if len(raw) > 4096 {
		return q, false
	}
	args, err := url.ParseQuery(raw)
	if err != nil {
		return q, false
	}
	for key, values := range args {
		if len(values) != 1 {
			return q, false
		}
		switch key {
		case "snapshot_id", "date", "block", "start_block", "end_block", "campus_id", "building_id", "q", "page", "page_size":
		default:
			return q, false
		}
	}

	snapshotID := args.Get("snapshot_id")
	if !parseSnapshotID(snapshotID, &q.SnapshotID) {
		return q, false
	}
	q.Date, err = time.Parse(time.DateOnly, args.Get("date"))
	if err != nil || q.Date.Year() < 1 {
		return q, false
	}
	q.StartBlock, q.EndBlock = args.Get("start_block"), args.Get("end_block")
	if args.Has("block") {
		block := args.Get("block")
		if args.Has("start_block") || args.Has("end_block") || !validQueryText(block, 198) {
			return q, false
		}
		q.StartBlock, q.EndBlock = block, block
	}
	for _, block := range []string{q.StartBlock, q.EndBlock} {
		if block != "" && !validQueryText(block, 198) {
			return q, false
		}
	}
	if args.Has("q") {
		keyword := args.Get("q")
		if !validSearchTerm(keyword) {
			return q, false
		}
		q.Keyword = keyword
	}
	if args.Has("page") {
		page, err := strconv.Atoi(args.Get("page"))
		if err != nil || page < 1 {
			return q, false
		}
		q.Page = page
	}
	if args.Has("page_size") {
		size, err := strconv.Atoi(args.Get("page_size"))
		if err != nil || size < 1 || size > 100 {
			return q, false
		}
		q.PageSize = size
	}
	if args.Has("campus_id") {
		campus := args.Get("campus_id")
		if args.Has("building_id") || !validQueryText(campus, 256) {
			return q, false
		}
		q.CampusID = campus
		return q, true
	}
	if len(args["building_id"]) != 1 {
		return q, false
	}

	campus, building, ok := parseBuildingID(args.Get("building_id"))
	if !ok {
		return q, false
	}
	q.CampusID, q.BuildingID = campus, building
	return q, true
}

// Source building IDs are scoped to a campus. The encoded pair identifies one
// building without a separate campus filter.
func parseBuildingID(value string) (string, string, bool) {
	encoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || !utf8.Valid(encoded) {
		return "", "", false
	}
	var building []string
	if err := json.Unmarshal(encoded, &building); err != nil || len(building) != 2 ||
		!validQueryText(building[0], 256) || !validQueryText(building[1], 256) {
		return "", "", false
	}
	return building[0], building[1], true
}

func encodeBuildingID(campus, building string) string {
	// A fixed array of strings always marshals successfully.
	pair, _ := json.Marshal([2]string{campus, building})
	return base64.RawURLEncoding.EncodeToString(pair)
}

func parseSnapshotID(value string, id *pgtype.UUID) bool {
	return snapshotIDPattern.MatchString(value) && id.Scan(value) == nil
}

func validQueryText(value string, maxBytes int) bool {
	return len(value) <= maxBytes && strings.TrimSpace(value) != "" && utf8.ValidString(value) && !strings.ContainsRune(value, '\x00')
}

func validSearchTerm(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, '\x00') && utf8.RuneCountInString(value) <= 80
}

func queryErrorCode(err error) ErrorCode {
	switch {
	case errors.Is(err, store.ErrNoPublishedData):
		return NoPublishedData
	case errors.Is(err, store.ErrSnapshotExpired):
		return SnapshotExpired
	case errors.Is(err, store.ErrDateOutOfCoverage):
		return DateOutOfCoverage
	case errors.Is(err, store.ErrInvalidBlock):
		return InvalidBlock
	case errors.Is(err, store.ErrInvalidBlockRange):
		return InvalidBlockRange
	case errors.Is(err, store.ErrLocationNotFound):
		return NotFound
	case errors.Is(err, context.DeadlineExceeded), pgconn.SafeToRetry(err):
		return StorageUnavailable
	}
	var connectError *pgconn.ConnectError
	var networkError net.Error
	if errors.As(err, &connectError) || errors.As(err, &networkError) {
		return StorageUnavailable
	}
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) {
		if strings.HasPrefix(pgError.Code, "08") || strings.HasPrefix(pgError.Code, "53") ||
			pgError.Code == "57P01" || pgError.Code == "57P02" || pgError.Code == "57P03" {
			return StorageUnavailable
		}
	}
	return InternalError
}
