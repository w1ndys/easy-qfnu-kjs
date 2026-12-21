package api

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
)

func writeRoomDay(w http.ResponseWriter, r *http.Request, s *store.Store) {
	q, ok := parseRoomDayQuery(r.URL.RawQuery)
	if !ok {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	day, err := s.ReadRoomDay(ctx, q)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	WriteData(w, q.SnapshotID.String(), struct {
		BuildingID     string               `json:"building_id"`
		CampusName     string               `json:"campus_name"`
		BuildingName   string               `json:"building_name"`
		UpstreamRoomID string               `json:"upstream_room_id"`
		RoomName       string               `json:"room_name"`
		Date           string               `json:"date"`
		Blocks         []store.RoomDayBlock `json:"blocks"`
	}{
		BuildingID:     encodeBuildingID(q.CampusID, q.BuildingID),
		CampusName:     day.CampusName,
		BuildingName:   day.BuildingName,
		UpstreamRoomID: q.UpstreamRoomID,
		RoomName:       day.RoomName,
		Date:           q.Date.Format(time.DateOnly),
		Blocks:         day.Blocks,
	})
}

func parseRoomDayQuery(raw string) (store.RoomDayQuery, bool) {
	var q store.RoomDayQuery
	if len(raw) > 4096 {
		return q, false
	}
	args, err := url.ParseQuery(raw)
	if err != nil || len(args) != 4 {
		return q, false
	}
	for key, values := range args {
		if len(values) != 1 {
			return q, false
		}
		switch key {
		case "snapshot_id", "date", "building_id", "upstream_room_id":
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
	if !validQueryText(q.UpstreamRoomID, 256) {
		return q, false
	}
	return q, true
}
