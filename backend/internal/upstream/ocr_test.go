package upstream

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("OCR_TEST_HELPER") == "1" {
		b, _ := io.ReadAll(os.Stdin)
		if string(b) != "synthetic-jpeg" || os.Getenv("JW_PASSWORD") != "" || os.Getenv("DATABASE_URL") != "" {
			os.Exit(2)
		}
		if os.Getenv("OCR_TEST_MODE") == "overflow" {
			fmt.Print(strings.Repeat("x", 1025))
			os.Exit(0)
		}
		if os.Getenv("OCR_TEST_MODE") == "unreadable" {
			os.Exit(3)
		}
		fmt.Print("1234\n")
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func TestCommandOCRIsolationAndOutputBound(t *testing.T) {
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("OCR_TEST_HELPER", "1")
	t.Setenv("JW_PASSWORD", "synthetic-secret")
	t.Setenv("DATABASE_URL", "synthetic-db-secret")
	solver := CommandSolver{Path: binary, Timeout: 3 * time.Second}
	answer, e := solver.Solve(context.Background(), []byte("synthetic-jpeg"))
	if e != nil || answer != "1234" {
		t.Fatal(answer, e)
	}
	t.Setenv("OCR_TEST_MODE", "overflow")
	if _, e = solver.Solve(context.Background(), []byte("synthetic-jpeg")); !IsKind(e, OCRUnavailable) {
		t.Fatal("unbounded OCR output", e)
	}
	t.Setenv("OCR_TEST_MODE", "unreadable")
	if _, e = solver.Solve(context.Background(), []byte("synthetic-jpeg")); !IsKind(e, CaptchaUnreadable) {
		t.Fatal("unreadable image was not distinguished", e)
	}
}
