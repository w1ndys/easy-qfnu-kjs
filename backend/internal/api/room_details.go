package api

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
)

func writeRoomDetails(w http.ResponseWriter, r *http.Request, s *store.Store) {
	q, ok := parseRoomDetailsQuery(r.URL.RawQuery)
	if !ok {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	details, err := s.ReadRoomDetails(ctx, q)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	records := details.Records
	if records == nil {
		records = make([]store.RoomDetailRecord, 0)
	}
	WriteData(w, q.SnapshotID.String(), struct {
		BuildingID     string                   `json:"building_id"`
		CampusName     string                   `json:"campus_name"`
		BuildingName   string                   `json:"building_name"`
		UpstreamRoomID string                   `json:"upstream_room_id"`
		RoomName       string                   `json:"room_name"`
		Date           string                   `json:"date"`
		Block          string                   `json:"block"`
		State          string                   `json:"state"`
		DetailStatus   string                   `json:"detail_status"`
		Records        []store.RoomDetailRecord `json:"records"`
	}{
		BuildingID:     encodeBuildingID(q.CampusID, q.BuildingID),
		CampusName:     details.CampusName,
		BuildingName:   details.BuildingName,
		UpstreamRoomID: q.UpstreamRoomID,
		RoomName:       details.RoomName,
		Date:           q.Date.Format(time.DateOnly),
		Block:          q.BlockCode,
		State:          details.State,
		DetailStatus:   details.DetailStatus,
		Records:        records,
	})
}

func parseRoomDetailsQuery(raw string) (store.RoomDetailsQuery, bool) {
	var q store.RoomDetailsQuery
	if len(raw) > 4096 {
		return q, false
	}
	args, err := url.ParseQuery(raw)
	if err != nil || len(args) != 5 {
		return q, false
	}
	for key, values := range args {
		if len(values) != 1 {
			return q, false
		}
		switch key {
		case "snapshot_id", "date", "building_id", "upstream_room_id", "block":
		default:
			return q, false
		}
	}
	if !parseSnapshotID(args.Get("snapshot_id"), &q.SnapshotID) {
		return q, false
	}
	q.Date, err = time.Parse(time.DateOnly, args.Get("date"))
	if err != nil || q.Date.Year() < 1 {
		return q, false
	}
	campus, building, ok := parseBuildingID(args.Get("building_id"))
	if !ok {
		return q, false
	}
	q.CampusID, q.BuildingID = campus, building
	q.UpstreamRoomID = args.Get("upstream_room_id")
	q.BlockCode = args.Get("block")
	if !validQueryText(q.UpstreamRoomID, 256) || !validQueryText(q.BlockCode, 198) {
		return q, false
	}
	return q, true
}
