// Package api contains the HTTP contract for the local query API.
package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/runtimeconfig"
)

// Page is the data payload of a paginated response.
type Page[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

type metadata struct {
	SnapshotID string `json:"snapshot_id,omitempty"`
	RequestID  string `json:"request_id"`
}

func newRequestID() string {
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40 // UUID v4
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

// WriteData accepts an empty snapshot ID when no data has been published.
func WriteData(w http.ResponseWriter, snapshotID string, data any) {
	writeData(w, http.StatusOK, snapshotID, data)
}

func writeData(w http.ResponseWriter, status int, snapshotID string, data any) {
	meta := metadata{SnapshotID: snapshotID, RequestID: newRequestID()}
	// Encode before committing HTTP 200 so a bad payload can still return JSON.
	body, err := json.Marshal(struct {
		Data any      `json:"data"`
		Meta metadata `json:"meta"`
	}{data, meta})
	if err != nil {
		writeError(w, meta.RequestID, InternalError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

type ErrorCode string

const (
	InvalidArgument      ErrorCode = "invalid_argument"
	NotFound             ErrorCode = "not_found"
	NoPublishedData      ErrorCode = "no_published_data"
	SnapshotExpired      ErrorCode = "snapshot_expired"
	DateOutOfCoverage    ErrorCode = "date_out_of_coverage"
	InvalidBlock         ErrorCode = "invalid_block"
	InvalidBlockRange    ErrorCode = "invalid_block_range"
	RunNotFound          ErrorCode = "run_not_found"
	SyncConfigIncomplete ErrorCode = "sync_config_incomplete"
	SyncInProgress       ErrorCode = "sync_in_progress"
	RunNotActive         ErrorCode = "run_not_active"
	InvalidConfig        ErrorCode = "invalid_config"
	InvalidCredentials   ErrorCode = "invalid_credentials"
	Unauthorized         ErrorCode = "unauthorized"
	Forbidden            ErrorCode = "forbidden"
	RateLimited          ErrorCode = "rate_limited"
	StorageUnavailable   ErrorCode = "storage_unavailable"
	InternalError        ErrorCode = "internal_error"
)

var publicErrors = map[ErrorCode]struct {
	status  int
	message string
}{
	InvalidArgument:      {http.StatusBadRequest, "请求参数无效"},
	NotFound:             {http.StatusNotFound, "未找到指定的校区、教学楼、教室或时段记录"},
	NoPublishedData:      {http.StatusConflict, "暂无已发布的数据"},
	SnapshotExpired:      {http.StatusGone, "数据版本已过期，请刷新后重试"},
	DateOutOfCoverage:    {http.StatusUnprocessableEntity, "查询日期超出数据覆盖范围"},
	InvalidBlock:         {http.StatusUnprocessableEntity, "所选大节不适用于该日期"},
	InvalidBlockRange:    {http.StatusUnprocessableEntity, "起始大节不能晚于终止大节"},
	RunNotFound:          {http.StatusNotFound, "未找到指定的运行记录"},
	SyncConfigIncomplete: {http.StatusUnprocessableEntity, "同步配置不完整，请检查同步配置"},
	SyncInProgress:       {http.StatusConflict, "已有同步任务正在运行"},
	RunNotActive:         {http.StatusConflict, "运行已结束，无法取消"},
	InvalidConfig:        {http.StatusUnprocessableEntity, "配置校验失败"},
	InvalidCredentials:   {http.StatusUnauthorized, "登录失败"},
	Unauthorized:         {http.StatusUnauthorized, "请先登录"},
	Forbidden:            {http.StatusForbidden, "请求校验失败"},
	RateLimited:          {http.StatusTooManyRequests, "请求过于频繁，请稍后重试"},
	StorageUnavailable:   {http.StatusServiceUnavailable, "数据暂时不可用，请稍后重试"},
	InternalError:        {http.StatusInternalServerError, "服务内部错误"},
}

// WriteError only exposes known codes and their fixed public messages.
func WriteError(w http.ResponseWriter, code ErrorCode) {
	writeError(w, newRequestID(), code)
}

func writeError(w http.ResponseWriter, requestID string, code ErrorCode) {
	spec, ok := publicErrors[code]
	if !ok {
		code = InternalError
		spec = publicErrors[code]
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{"code": code, "message": spec.message},
		"meta":  metadata{RequestID: requestID},
	})
}

func writeInvalidConfig(w http.ResponseWriter, requestID string, issues []runtimeconfig.Issue) {
	spec := publicErrors[InvalidConfig]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code": InvalidConfig, "message": spec.message, "issues": issues,
		},
		"meta": metadata{RequestID: requestID},
	})
}
