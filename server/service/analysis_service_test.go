package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source/llm"
)

// newAnalysisDB returns an in-memory SQLite with analysis_reports migrated.
func newAnalysisDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AnalysisReport{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// newAnalysisSvc wires a service backed by a single mock LLM + nil market/news.
func newAnalysisSvc(t *testing.T, mock *llm.MockProvider) (*service.AnalysisService, *gorm.DB) {
	db := newAnalysisDB(t)
	mgr, err := llm.NewManagerFromProviders([]llm.Provider{mock}, "mock", nil)
	if err != nil {
		t.Fatalf("mgr: %v", err)
	}
	return service.NewAnalysisService(db, mgr, nil, nil, nil, nil), db
}

// ---- Analyze happy path ----

func TestAnalyze_Success(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{
		Name: "mock",
		FixedResponse: `{
			"score": 78,
			"action": "buy",
			"trend": "bull",
			"confidence": 0.7,
			"summary": "ok",
			"key_points": ["x"],
			"risks": [],
			"catalysts": []
		}`,
	})
	svc, db := newAnalysisSvc(t, mock)

	report, err := svc.Analyze(context.Background(), service.AnalyzeRequest{
		TSCode: "600519.SH",
		AsOf:   time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("analyze err: %v", err)
	}
	if report.Status != model.AnalysisStatusSuccess {
		t.Fatalf("expected status=success, got %q (err=%q)", report.Status, report.ErrMessage)
	}
	if report.Score != 78 || report.Action != "buy" || report.Trend != "bull" {
		t.Fatalf("unexpected fields: %+v", report)
	}
	if report.Provider != "mock" {
		t.Fatalf("expected provider=mock, got %q", report.Provider)
	}
	if report.Dashboard == "" {
		t.Fatal("expected Dashboard JSON to be populated")
	}
	// Verify row exists in DB
	var got model.AnalysisReport
	if err := db.First(&got, report.ID).Error; err != nil {
		t.Fatalf("row not persisted: %v", err)
	}
}

func TestAnalyze_LLMErrorPersistsFailure(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{
		ChatErr: llm.Wrap("mock", llm.ErrProviderUnavailable),
	})
	svc, db := newAnalysisSvc(t, mock)

	report, err := svc.Analyze(context.Background(), service.AnalyzeRequest{
		TSCode: "600519.SH",
	})
	if err != nil {
		t.Fatalf("analyze should swallow LLM err, got: %v", err)
	}
	if report.Status != model.AnalysisStatusFailed {
		t.Fatalf("expected status=failed, got %q", report.Status)
	}
	if report.ErrMessage == "" {
		t.Fatal("expected ErrMessage populated")
	}
	var got model.AnalysisReport
	if err := db.First(&got, report.ID).Error; err != nil {
		t.Fatalf("row not persisted: %v", err)
	}
	if got.Status != model.AnalysisStatusFailed {
		t.Fatalf("DB row status wrong: %q", got.Status)
	}
}

func TestAnalyze_ParseErrorPersistsFailure(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{FixedResponse: "this is not JSON"})
	svc, _ := newAnalysisSvc(t, mock)

	report, err := svc.Analyze(context.Background(), service.AnalyzeRequest{TSCode: "600519.SH"})
	if err != nil {
		t.Fatalf("analyze should swallow parse err: %v", err)
	}
	if report.Status != model.AnalysisStatusFailed {
		t.Fatalf("expected status=failed, got %q", report.Status)
	}
	if !strings.Contains(report.ErrMessage, "parse dashboard") {
		t.Fatalf("expected parse error message, got %q", report.ErrMessage)
	}
}

func TestAnalyze_EmptyTSCode(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{})
	svc, _ := newAnalysisSvc(t, mock)
	_, err := svc.Analyze(context.Background(), service.AnalyzeRequest{TSCode: ""})
	if err == nil {
		t.Fatal("expected error for empty ts_code")
	}
	if !errors.Is(err, service.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest, got %v", err)
	}
}

// ---- GetByID / List ----

func TestGetByID_NotFound(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{})
	svc, _ := newAnalysisSvc(t, mock)
	_, err := svc.GetByID(context.Background(), 9999)
	if err == nil {
		t.Fatal("expected not-found")
	}
	if !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestGetByID_Found(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{FixedResponse: `{"score": 60, "action": "hold"}`})
	svc, _ := newAnalysisSvc(t, mock)
	report, _ := svc.Analyze(context.Background(), service.AnalyzeRequest{TSCode: "000001.SZ"})
	got, err := svc.GetByID(context.Background(), report.ID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.ID != report.ID {
		t.Fatalf("id mismatch")
	}
}

func TestList_FilterByTSCode(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{FixedResponse: `{"score": 50, "action": "hold"}`})
	svc, _ := newAnalysisSvc(t, mock)
	for i := 0; i < 3; i++ {
		_, _ = svc.Analyze(context.Background(), service.AnalyzeRequest{TSCode: "600519.SH"})
	}
	for i := 0; i < 2; i++ {
		_, _ = svc.Analyze(context.Background(), service.AnalyzeRequest{TSCode: "000001.SZ"})
	}
	rows, total, err := svc.List(context.Background(), service.ListFilter{TSCode: "600519.SH"})
	if err != nil {
		t.Fatalf("list err: %v", err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("expected 3 rows, got total=%d rows=%d", total, len(rows))
	}
}

func TestList_FilterByStatus(t *testing.T) {
	successMock := llm.NewMock(llm.MockConfig{FixedResponse: `{"score": 50}`})
	failMock := llm.NewMock(llm.MockConfig{ChatErr: llm.Wrap("x", llm.ErrProviderUnavailable)})

	db := newAnalysisDB(t)
	mgrSuccess, _ := llm.NewManagerFromProviders([]llm.Provider{successMock}, "mock", nil)
	mgrFail, _ := llm.NewManagerFromProviders([]llm.Provider{failMock}, "mock", nil)

	svcOk := service.NewAnalysisService(db, mgrSuccess, nil, nil, nil, nil)
	svcFail := service.NewAnalysisService(db, mgrFail, nil, nil, nil, nil)

	for i := 0; i < 2; i++ {
		_, _ = svcOk.Analyze(context.Background(), service.AnalyzeRequest{TSCode: "A"})
	}
	for i := 0; i < 3; i++ {
		_, _ = svcFail.Analyze(context.Background(), service.AnalyzeRequest{TSCode: "B"})
	}

	rows, total, err := svcOk.List(context.Background(), service.ListFilter{Status: model.AnalysisStatusFailed})
	if err != nil {
		t.Fatalf("list err: %v", err)
	}
	if total != 3 {
		t.Fatalf("expected 3 failed rows, got %d", total)
	}
	for _, r := range rows {
		if r.Status != model.AnalysisStatusFailed {
			t.Fatalf("expected failed, got %q", r.Status)
		}
	}
}

// ---- confidence decimal roundtrip ----

func TestAnalyze_ConfidenceDecimalRoundtrip(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{
		FixedResponse: `{"score": 50, "action": "hold", "trend": "sideways", "confidence": 0.42}`,
	})
	svc, _ := newAnalysisSvc(t, mock)
	report, _ := svc.Analyze(context.Background(), service.AnalyzeRequest{TSCode: "x"})
	if !report.Confidence.Valid {
		t.Fatal("expected Confidence.Valid")
	}
	got := report.Confidence.Decimal.InexactFloat64()
	if got < 0.41 || got > 0.43 {
		t.Fatalf("expected ~0.42, got %v", got)
	}
}