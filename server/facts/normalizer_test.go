package facts

import (
	"errors"
	"testing"
	"time"
)

func TestNormalizeFact_RejectsMissingIdentity(t *testing.T) {
	_, err := NormalizeFact(Fact{SubjectID: "", Metric: "close"})
	if !errors.Is(err, ErrInvalidFact) {
		t.Fatalf("err = %v, want ErrInvalidFact", err)
	}
}

func TestNormalizeFact_TrimsIdentityAndPreservesValue(t *testing.T) {
	got, err := NormalizeFact(Fact{
		SubjectType: SubjectStock,
		SubjectID:   " 600519.sh ",
		Metric:      " close ",
		Value:       "123.450000000000000001",
	})
	if err != nil {
		t.Fatalf("NormalizeFact() error = %v", err)
	}
	if got.SubjectID != "600519.SH" || got.Metric != "close" {
		t.Fatalf("normalized identity = %+v", got)
	}
	if got.Value != "123.450000000000000001" {
		t.Fatalf("value lost precision: %q", got.Value)
	}
	if got.NumericValue != "123.450000000000000001" {
		t.Fatalf("numeric value was not kept exact: %q", got.NumericValue)
	}
}

func TestNormalizeFact_DefaultsSourceAndFreshness(t *testing.T) {
	got, err := NormalizeFact(Fact{SubjectID: "000001.sz", Metric: " close ", Value: "not-a-number"})
	if err != nil {
		t.Fatalf("NormalizeFact() error = %v", err)
	}
	if got.SubjectID != "000001.SZ" || got.Source != SourceUnknown || got.Freshness != FreshnessUnknown {
		t.Fatalf("unexpected normalized defaults: %+v", got)
	}
	if got.NumericValue != "" {
		t.Fatalf("non-numeric value got NumericValue = %q", got.NumericValue)
	}
}

func TestNormalizeFact_RejectsWhitespaceMetric(t *testing.T) {
	_, err := NormalizeFact(Fact{SubjectID: "600519.SH", Metric: "   "})
	if !errors.Is(err, ErrInvalidFact) {
		t.Fatalf("err = %v, want ErrInvalidFact", err)
	}
}

func TestNormalizeFact_PreservesZeroTimestamp(t *testing.T) {
	got, err := NormalizeFact(Fact{SubjectID: "600519.SH", Metric: "close"})
	if err != nil || !got.ObservedAt.Equal(time.Time{}) {
		t.Fatalf("zero observed time changed: got=%+v err=%v", got, err)
	}
}
