// Package forecast contains the model-runtime boundary for Phase G13.3.
//
// The package deliberately owns ONNX-facing concepts (runtime config,
// feature vectors, prediction output semantics) while service/ owns DB
// reads and HTTP-facing DTOs. That keeps the cgo-heavy runtime boundary
// isolated from the rest of the server.
package forecast

import (
	"context"
	"errors"
	"fmt"
)

var (
	// ErrRuntimeUnavailable means the configured inference runtime cannot
	// run in this process (missing shared library, missing model artifact,
	// or built without the onnxruntime tag).
	ErrRuntimeUnavailable = errors.New("forecast runtime unavailable")
	// ErrBadFeatureVector means the feature count / names don't match the
	// configured ONNX input contract.
	ErrBadFeatureVector = errors.New("bad forecast feature vector")
)

// RuntimeConfig is the minimal contract an ONNX model artifact must
// declare for Go-side inference.
type RuntimeConfig struct {
	Runtime           string
	ArtifactPath      string
	SharedLibraryPath string
	InputName         string
	OutputName        string
	FeatureNames      []string
	OutputSize        int
}

// FeatureVector is one model input row. Values must follow Names order.
type FeatureVector struct {
	Names  []string
	Values []float32
}

// FeatureMap returns a JSON-friendly representation of the feature row.
func (v FeatureVector) FeatureMap() map[string]float32 {
	out := make(map[string]float32, len(v.Values))
	for i, value := range v.Values {
		name := fmt.Sprintf("f_%02d", i)
		if i < len(v.Names) && v.Names[i] != "" {
			name = v.Names[i]
		}
		out[name] = value
	}
	return out
}

// Prediction is the normalized output of a runtime inference call.
type Prediction struct {
	Direction  int16
	ProbUp     float32
	ProbDown   float32
	Confidence float32
}

// Runtime is implemented by ONNX Runtime Go and by small test doubles.
type Runtime interface {
	Name() string
	Predict(ctx context.Context, features FeatureVector) (Prediction, error)
	Close() error
}

// ValidateFeatureVector checks the fixed-shape G13.3 contract.
func ValidateFeatureVector(features FeatureVector, want int) error {
	if want <= 0 {
		return nil
	}
	if len(features.Values) != want {
		return fmt.Errorf("%w: got %d values, want %d", ErrBadFeatureVector, len(features.Values), want)
	}
	if len(features.Names) > 0 && len(features.Names) != len(features.Values) {
		return fmt.Errorf("%w: got %d names for %d values", ErrBadFeatureVector, len(features.Names), len(features.Values))
	}
	return nil
}

// StaticRuntime is a deterministic in-process runtime for tests and
// dev smoke paths. It is not wired from config; production config uses
// Runtime=onnx.
type StaticRuntime struct {
	Result Prediction
}

func (r StaticRuntime) Name() string { return "static" }
func (r StaticRuntime) Predict(context.Context, FeatureVector) (Prediction, error) {
	return r.Result, nil
}
func (r StaticRuntime) Close() error { return nil }
