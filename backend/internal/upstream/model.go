package upstream

import (
	"context"
	"errors"
	"fmt"
	"time"
	_ "time/tzdata"
)

var Shanghai = mustLocation()

func mustLocation() *time.Location {
	l, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic(err)
	}
	return l
}

type Kind string

const (
	Transport         Kind = "transport"
	SessionExpired    Kind = "session_expired"
	LoginRejected     Kind = "login_rejected"
	PermissionDenied  Kind = "permission_denied"
	InvalidStructure  Kind = "invalid_structure"
	OCRUnavailable    Kind = "ocr_unavailable"
	CaptchaUnreadable Kind = "captcha_unreadable"
)

// Error contains no response bodies, credentials or wrapped transport errors.
type Error struct {
	Kind      Kind
	Operation string
	Status    int
}

func (e *Error) Error() string {
	return fmt.Sprintf("upstream %s: %s (http %d)", e.Operation, e.Kind, e.Status)
}
func IsKind(err error, k Kind) bool { var e *Error; return errors.As(err, &e) && e.Kind == k }
func structure(op string) error     { return &Error{Kind: InvalidStructure, Operation: op} }

type Option struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Term struct {
	ID       string   `json:"id"`
	Mode     string   `json:"mode"`
	Campuses []Option `json:"campuses"`
}
type Calendar struct {
	SampleDate  time.Time `json:"sample_date"`
	Week        int       `json:"week"`
	TotalWeeks  int       `json:"total_weeks"`
	FirstMonday time.Time `json:"first_monday"`
}

func NewCalendar(now time.Time, w, total int) (Calendar, error) {
	if w < 1 || total < w || total > 60 {
		return Calendar{}, structure("calendar")
	}
	d := Date(now)
	day := (int(d.Weekday()) + 6) % 7
	return Calendar{d, w, total, d.AddDate(0, 0, -day-(w-1)*7)}, nil
}
func Date(t time.Time) time.Time {
	t = t.In(Shanghai)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, Shanghai)
}
func (c Calendar) Start() time.Time { return c.FirstMonday.AddDate(0, 0, (c.Week-1)*7) }
func (c Calendar) End() time.Time   { return c.FirstMonday.AddDate(0, 0, c.TotalWeeks*7-1) }

type MatrixRequest struct {
	Term, Mode, Campus, Building string
	Week                         int
}
type Block struct {
	Weekday  int    `json:"weekday"`
	Code     string `json:"code"`
	Sections []int  `json:"sections"`
	Start    string `json:"start"`
	End      string `json:"end"`
}
type Cell struct {
	Raw   string `json:"raw"`
	State string `json:"state"`
}
type Room struct {
	ID    string
	Name  string
	Cells []Cell
}
type Matrix struct {
	Request MatrixRequest
	Bounds  map[string]string
	Blocks  []Block
	Rooms   []Room
}
type Detail map[string]string

// Source exposes only read operations; no booking or academic write endpoints exist here.
type Source interface {
	Login(context.Context) error
	Calendar(context.Context) (Calendar, error)
	Term(context.Context) (Term, error)
	Buildings(context.Context, string) ([]Option, error)
	InitSections(context.Context, Term) (int, error)
	Matrix(context.Context, MatrixRequest) (Matrix, error)
	Details(context.Context, Matrix, string, Block) ([]Detail, error)
}

func Classify(raw string) string {
	if raw == "" {
		return "free"
	}
	n := 0
	for _, r := range raw {
		switch r {
		case '◆', 'Ｊ', 'Ｘ', 'Κ', 'Ｇ', 'Ｌ', 'M':
			n++
		default:
			return "unknown"
		}
	}
	if n > 1 {
		return "compound"
	}
	switch raw {
	case "◆":
		return "teaching"
	case "Ｊ":
		return "borrowed"
	case "Ｘ":
		return "locked"
	case "Κ":
		return "exam"
	case "Ｇ":
		return "fixed_change"
	case "Ｌ":
		return "temporary_change"
	case "M":
		return "cross_mode"
	}
	return "unknown"
}
