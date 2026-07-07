package forecast_test

import (
	"context"
	"errors"
	"testing"

	"alphahunter/forecast"
)

func staticEngine(t *testing.T, names []string, result forecast.Prediction) *forecast.Engine {
	t.Helper()
	e, err := forecast.NewEngine(forecast.EngineConfig{
		ModelName:    "unit",
		Version:      "test",
		Horizon:      1,
		FeatureNames: names,
	}, forecast.StaticRuntime{Result: result})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return e
}

func TestNewEngineDefaults(t *testing.T) {
	e, err := forecast.NewEngine(forecast.EngineConfig{}, forecast.StaticRuntime{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	if e.ModelName() != "onnx_forecast" {
		t.Errorf("model name = %q, want onnx_forecast", e.ModelName())
	}
	if e.Version() != "dev" {
		t.Errorf("version = %q, want dev", e.Version())
	}
	if e.Horizon() != 1 {
		t.Errorf("horizon = %d, want 1", e.Horizon())
	}
	if e.RuntimeName() != "static" {
		t.Errorf("runtime = %q, want static", e.RuntimeName())
	}
}

func TestNewEngineNilRuntime(t *testing.T) {
	_, err := forecast.NewEngine(forecast.EngineConfig{}, nil)
	if !errors.Is(err, forecast.ErrRuntimeUnavailable) {
		t.Fatalf("err = %v, want ErrRuntimeUnavailable", err)
	}
}

func TestValidateFeatureVector(t *testing.T) {
	fv := forecast.FeatureVector{
		Names:  []string{"a", "b"},
		Values: []float32{1, 2},
	}
	if err := forecast.ValidateFeatureVector(fv, 2); err != nil {
		t.Errorf("valid vector rejected: %v", err)
	}
	// want<=0 means "no contract" — always accepted.
	if err := forecast.ValidateFeatureVector(fv, 0); err != nil {
		t.Errorf("want=0 should skip validation: %v", err)
	}
	// count mismatch
	if err := forecast.ValidateFeatureVector(fv, 3); !errors.Is(err, forecast.ErrBadFeatureVector) {
		t.Errorf("count mismatch err = %v, want ErrBadFeatureVector", err)
	}
	// names/values length mismatch
	bad := forecast.FeatureVector{Names: []string{"a"}, Values: []float32{1, 2}}
	if err := forecast.ValidateFeatureVector(bad, 2); !errors.Is(err, forecast.ErrBadFeatureVector) {
		t.Errorf("names mismatch err = %v, want ErrBadFeatureVector", err)
	}
}

func TestFeatureMapNamingFallback(t *testing.T) {
	fv := forecast.FeatureVector{
		Names:  []string{"return_1d", ""},
		Values: []float32{0.1, 0.2, 0.3},
	}
	m := fv.FeatureMap()
	if m["return_1d"] != 0.1 {
		t.Errorf("named feature = %v, want 0.1", m["return_1d"])
	}
	// index 1 has empty name -> fallback f_01; index 2 has no name -> f_02
	if _, ok := m["f_01"]; !ok {
		t.Errorf("expected fallback key f_01, got %v", m)
	}
	if m["f_02"] != 0.3 {
		t.Errorf("f_02 = %v, want 0.3", m["f_02"])
	}
}

func TestEnginePredictStatic(t *testing.T) {
	want := forecast.Prediction{Direction: 1, ProbUp: 0.7, ProbDown: 0.3, Confidence: 0.7}
	e := staticEngine(t, []string{"a", "b"}, want)
	got, err := e.Predict(context.Background(), forecast.FeatureVector{Values: []float32{1, 2}})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if got != want {
		t.Errorf("prediction = %+v, want %+v", got, want)
	}
}

func TestEnginePredictBadVector(t *testing.T) {
	e := staticEngine(t, []string{"a", "b"}, forecast.Prediction{})
	// 3 values against a 2-feature contract must fail before hitting runtime.
	_, err := e.Predict(context.Background(), forecast.FeatureVector{Values: []float32{1, 2, 3}})
	if !errors.Is(err, forecast.ErrBadFeatureVector) {
		t.Fatalf("err = %v, want ErrBadFeatureVector", err)
	}
}

func TestONNXRuntimeUnavailableDefaultBuild(t *testing.T) {
	// Default build (no -tags onnxruntime): the stub must refuse.
	_, err := forecast.NewONNXRuntime(forecast.RuntimeConfig{Runtime: "onnx", ArtifactPath: "x.onnx"})
	if !errors.Is(err, forecast.ErrRuntimeUnavailable) {
		t.Fatalf("err = %v, want ErrRuntimeUnavailable", err)
	}
}
