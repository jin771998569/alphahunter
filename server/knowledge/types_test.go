package knowledge

import (
	"reflect"
	"testing"
	"time"
)

func TestEvidenceExposesFactProvenance(t *testing.T) {
	when := time.Date(2026, 9, 18, 9, 30, 0, 0, time.UTC)
	evidence := Evidence{
		EvidenceType: "market_fact",
		AsOf:         when,
		Freshness:    "realtime",
		Confidence:   0.98,
	}

	if evidence.EvidenceType != "market_fact" || !evidence.AsOf.Equal(when) ||
		evidence.Freshness != "realtime" || evidence.Confidence != 0.98 {
		t.Fatalf("evidence provenance fields were not preserved: %+v", evidence)
	}

	if got := reflect.TypeOf(evidence).Field(0).Tag.Get("json"); got != "document_id" {
		t.Fatalf("existing evidence JSON contract changed, first tag = %q", got)
	}
}
