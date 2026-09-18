package facts

import (
	"errors"
	"testing"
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
}
