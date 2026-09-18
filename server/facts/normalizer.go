package facts

import (
	"errors"
	"strings"
)

var ErrInvalidFact = errors.New("invalid market fact")

func NormalizeFact(fact Fact) (Fact, error) {
	fact.SubjectID = normalizeSubjectID(fact.SubjectID)
	fact.Metric = strings.ToLower(strings.TrimSpace(fact.Metric))
	fact.Value = strings.TrimSpace(fact.Value)
	fact.Unit = strings.TrimSpace(fact.Unit)
	if fact.SubjectID == "" || fact.Metric == "" {
		return Fact{}, ErrInvalidFact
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
