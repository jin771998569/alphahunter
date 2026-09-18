package facts

import (
	"errors"
	"math/big"
	"strings"
)

var ErrInvalidFact = errors.New("invalid market fact")

func NormalizeFact(fact Fact) (Fact, error) {
	fact.SubjectID = normalizeSubjectID(fact.SubjectID)
	fact.Metric = strings.ToLower(strings.TrimSpace(fact.Metric))
	fact.Value = strings.TrimSpace(fact.Value)
	fact.Unit = strings.TrimSpace(fact.Unit)
	if fact.Source == "" {
		fact.Source = SourceUnknown
	}
	if fact.Freshness == "" {
		fact.Freshness = FreshnessUnknown
	}
	if fact.SubjectID == "" || fact.Metric == "" {
		return Fact{}, ErrInvalidFact
	}
	if fact.Value != "" && fact.NumericValue == "" {
		if _, ok := new(big.Rat).SetString(fact.Value); ok {
			// Keep the original decimal text. Rat.SetString validates it
			// without routing it through float64 and losing precision.
			fact.NumericValue = fact.Value
		}
	}

	return fact, nil
}

func normalizeSubjectID(subjectID string) string {
	value := strings.ToUpper(strings.TrimSpace(subjectID))
	for _, suffix := range []string{".SH", ".SZ", ".BJ"} {
		if strings.HasSuffix(value, suffix) {
			return strings.TrimSpace(strings.TrimSuffix(value, suffix)) + suffix
		}
	}
	return value
}
