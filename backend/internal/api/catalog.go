package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
)

func writeCatalog(w http.ResponseWriter, r *http.Request, s *store.Store) {
	if len(r.URL.RawQuery) > 4096 {
		WriteError(w, InvalidArgument)
		return
	}
	args, err := url.ParseQuery(r.URL.RawQuery)
	var id pgtype.UUID
	if err != nil || len(args) != 1 || len(args["snapshot_id"]) != 1 || !parseSnapshotID(args.Get("snapshot_id"), &id) {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	catalog, err := s.ReadCatalog(ctx, id)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	type building struct {
		store.CatalogBuilding
		ID string `json:"building_id"`
	}
	buildings := make([]building, 0, len(catalog.Buildings))
	for _, entry := range catalog.Buildings {
		// A fixed array of strings always marshals successfully.
		pair, _ := json.Marshal([2]string{entry.CampusID, entry.SourceID})
		buildings = append(buildings, building{entry, base64.RawURLEncoding.EncodeToString(pair)})
	}
	WriteData(w, id.String(), struct {
		CoverageStart string               `json:"coverage_start"`
		CoverageEnd   string               `json:"coverage_end"`
		Buildings     []building           `json:"buildings"`
		Blocks        []store.CatalogBlock `json:"blocks"`
	}{catalog.CoverageStart, catalog.CoverageEnd, buildings, catalog.Blocks})
}
