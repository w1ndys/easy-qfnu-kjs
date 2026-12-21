package api

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
)

type screenBlockResponse struct {
	Code      string `json:"code"`
	Sections  []int  `json:"sections"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

type screenSelectionResponse struct {
	SnapshotID      string              `json:"snapshot_id"`
	Term            string              `json:"term"`
	SyncedAt        string              `json:"synced_at"`
	CoverageStart   string              `json:"coverage_start"`
	CoverageEnd     string              `json:"coverage_end"`
	DetailsComplete bool                `json:"details_complete"`
	Date            string              `json:"date"`
	Weekday         int                 `json:"weekday"`
	Block           screenBlockResponse `json:"block"`
	CampusID        string              `json:"campus_id,omitempty"`
	CampusName      string              `json:"campus_name,omitempty"`
}

type screenBuildingResponse struct {
	store.ScreenBuilding
	BuildingID string `json:"building_id"`
}

type screenRunSummaryResponse struct {
	RunID         string `json:"run_id"`
	State         string `json:"state"`
	Phase         string `json:"phase"`
	MatricesTotal int    `json:"matrices_total"`
	MatricesDone  int    `json:"matrices_done"`
	DetailsTotal  int64  `json:"details_total"`
	DetailsDone   int64  `json:"details_done"`
	StartedAt     string `json:"started_at"`
	UpdatedAt     string `json:"updated_at"`
}

type screenQueryBuildingResponse struct {
	store.ScreenQueryBuilding
	BuildingID string `json:"building_id"`
}

type screenQueryInsightsResponse struct {
	WindowDays    int                           `json:"window_days"`
	TotalSearches int64                         `json:"total_searches"`
	TopBuildings  []screenQueryBuildingResponse `json:"top_buildings"`
	TopTimeRanges []store.ScreenQueryTimeRange  `json:"top_time_ranges"`
}

func writeScreenSummary(w http.ResponseWriter, r *http.Request, s *store.Store) {
	q, ok := parseScreenQuery(r.URL.RawQuery)
	if !ok {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	summary, err := s.ReadScreenSummary(ctx, q)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	syncedAt := ""
	if !summary.PublishedAt.IsZero() {
		syncedAt = summary.PublishedAt.UTC().Format(time.RFC3339)
	}
	buildings := make([]screenBuildingResponse, 0, len(summary.Buildings))
	for _, building := range summary.Buildings {
		buildings = append(buildings, screenBuildingResponse{
			ScreenBuilding: building,
			BuildingID:     encodeBuildingID(building.CampusID, building.SourceBuildingID),
		})
	}
	var runSummary *screenRunSummaryResponse
	if summary.RunSummary != nil {
		runSummary = &screenRunSummaryResponse{
			RunID: summary.RunSummary.ID, State: summary.RunSummary.State, Phase: summary.RunSummary.Phase,
			MatricesTotal: summary.RunSummary.MatricesTotal, MatricesDone: summary.RunSummary.MatricesDone,
			DetailsTotal: summary.RunSummary.DetailsTotal, DetailsDone: summary.RunSummary.DetailsDone,
			StartedAt: summary.RunSummary.StartedAt.UTC().Format(time.RFC3339),
			UpdatedAt: summary.RunSummary.UpdatedAt.UTC().Format(time.RFC3339),
		}
	}
	queryBuildings := make([]screenQueryBuildingResponse, 0, len(summary.QueryInsights.TopBuildings))
	for _, building := range summary.QueryInsights.TopBuildings {
		queryBuildings = append(queryBuildings, screenQueryBuildingResponse{
			ScreenQueryBuilding: building,
			BuildingID:          encodeBuildingID(building.CampusID, building.SourceBuildingID),
		})
	}
	WriteData(w, summary.SnapshotID, struct {
		Selection     screenSelectionResponse     `json:"selection"`
		Totals        store.ScreenTotals          `json:"totals"`
		Buildings     []screenBuildingResponse    `json:"buildings"`
		Heatmap       []store.ScreenHeatmapCell   `json:"heatmap"`
		RunSummary    *screenRunSummaryResponse   `json:"run_summary"`
		QueryInsights screenQueryInsightsResponse `json:"query_insights"`
	}{
		Selection: screenSelectionResponse{
			SnapshotID:      summary.SnapshotID,
			Term:            summary.Term,
			SyncedAt:        syncedAt,
			CoverageStart:   summary.CoverageStart,
			CoverageEnd:     summary.CoverageEnd,
			DetailsComplete: summary.DetailsComplete,
			Date:            q.Date.Format(time.DateOnly),
			Weekday:         summary.Weekday,
			Block: screenBlockResponse{
				Code: summary.Block.Code, Sections: summary.Block.Sections,
				StartTime: summary.Block.StartTime, EndTime: summary.Block.EndTime,
			},
			CampusID: summary.CampusID, CampusName: summary.CampusName,
		},
		Totals:     summary.Totals,
		Buildings:  buildings,
		Heatmap:    summary.Heatmap,
		RunSummary: runSummary,
		QueryInsights: screenQueryInsightsResponse{
			WindowDays: summary.QueryInsights.WindowDays, TotalSearches: summary.QueryInsights.TotalSearches,
			TopBuildings: queryBuildings, TopTimeRanges: summary.QueryInsights.TopTimeRanges,
		},
	})
}

func parseScreenQuery(raw string) (store.ScreenQuery, bool) {
	var q store.ScreenQuery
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
		case "snapshot_id", "date", "block", "campus_id":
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
	q.Block = args.Get("block")
	if !validQueryText(q.Block, 198) {
		return q, false
	}
	if args.Has("campus_id") {
		q.CampusID = args.Get("campus_id")
		if !validQueryText(q.CampusID, 256) {
			return q, false
		}
	}
	return q, true
}
