package service

import "testing"

func TestIndustryStrength_NormalizesAndRedistributesMissingWeights(t *testing.T) {
	full := ScoreIndustryStrength(IndustryStrengthInput{
		Momentum: ptrFloat(80), ThemeHeat: ptrFloat(70), Capital: ptrFloat(60),
		Sentiment: ptrFloat(50), Prosperity: ptrFloat(40), Crowding: ptrFloat(10),
	}, DefaultIndustryStrengthWeights())
	if full.Score < 0 || full.Score > 100 {
		t.Fatalf("score=%v, want [0,100]", full.Score)
	}

	withoutNews := ScoreIndustryStrength(IndustryStrengthInput{
		Momentum: ptrFloat(80), ThemeHeat: ptrFloat(70), Capital: ptrFloat(60),
		Prosperity: ptrFloat(40), Crowding: ptrFloat(10),
	}, DefaultIndustryStrengthWeights())
	if withoutNews.Score <= 0 || withoutNews.Score >= 100 {
		t.Fatalf("redistributed score=%v, want usable range", withoutNews.Score)
	}
	if len(withoutNews.Warnings) == 0 {
		t.Fatal("expected missing-dimension warning")
	}
}

func TestIndustryStrength_CrowdingLowersScore(t *testing.T) {
	low := ScoreIndustryStrength(IndustryStrengthInput{
		Momentum: ptrFloat(80), ThemeHeat: ptrFloat(80), Capital: ptrFloat(80),
		Sentiment: ptrFloat(80), Prosperity: ptrFloat(80), Crowding: ptrFloat(10),
	}, DefaultIndustryStrengthWeights())
	high := ScoreIndustryStrength(IndustryStrengthInput{
		Momentum: ptrFloat(80), ThemeHeat: ptrFloat(80), Capital: ptrFloat(80),
		Sentiment: ptrFloat(80), Prosperity: ptrFloat(80), Crowding: ptrFloat(90),
	}, DefaultIndustryStrengthWeights())
	if high.Score >= low.Score {
		t.Fatalf("high crowding score=%v, low crowding score=%v", high.Score, low.Score)
	}
}

func TestIndustryStrength_EqualInputsProduceEqualScores(t *testing.T) {
	weights := DefaultIndustryStrengthWeights()
	a := ScoreIndustryStrength(IndustryStrengthInput{Momentum: ptrFloat(50), ThemeHeat: ptrFloat(50)}, weights)
	b := ScoreIndustryStrength(IndustryStrengthInput{Momentum: ptrFloat(50), ThemeHeat: ptrFloat(50)}, weights)
	if a.Score != b.Score {
		t.Fatalf("scores differ: %v vs %v", a.Score, b.Score)
	}
}

func ptrFloat(v float64) *float64 { return &v }
