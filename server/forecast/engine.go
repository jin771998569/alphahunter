package forecast

import (
	"context"
	"fmt"
)

// Engine owns model metadata + runtime invocation. It is intentionally
// tiny; feature extraction and DB persistence live in service/.
type Engine struct {
	modelName string
	version   string
	horizon   int
	runtime   Runtime
	features  []string
}

// EngineConfig is stable metadata that gets echoed in API responses.
type EngineConfig struct {
	ModelName    string
	Version      string
	Horizon      int
	FeatureNames []string
}

func NewEngine(cfg EngineConfig, runtime Runtime) (*Engine, error) {
	if runtime == nil {
		return nil, fmt.Errorf("%w: nil runtime", ErrRuntimeUnavailable)
	}
	if cfg.ModelName == "" {
		cfg.ModelName = "onnx_forecast"
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.Horizon <= 0 {
		cfg.Horizon = 1
	}
	features := append([]string(nil), cfg.FeatureNames...)
	return &Engine{
		modelName: cfg.ModelName,
		version:   cfg.Version,
		horizon:   cfg.Horizon,
		runtime:   runtime,
		features:  features,
	}, nil
}

func (e *Engine) ModelName() string { return e.modelName }
func (e *Engine) Version() string   { return e.version }
func (e *Engine) Horizon() int      { return e.horizon }
func (e *Engine) RuntimeName() string {
	if e.runtime == nil {
		return ""
	}
	return e.runtime.Name()
}
func (e *Engine) FeatureNames() []string { return append([]string(nil), e.features...) }

func (e *Engine) Predict(ctx context.Context, features FeatureVector) (Prediction, error) {
	if e == nil || e.runtime == nil {
		return Prediction{}, fmt.Errorf("%w: nil engine", ErrRuntimeUnavailable)
	}
	if len(features.Names) == 0 && len(e.features) > 0 {
		features.Names = e.FeatureNames()
	}
	if err := ValidateFeatureVector(features, len(e.features)); err != nil {
		return Prediction{}, err
	}
	return e.runtime.Predict(ctx, features)
}

func (e *Engine) Close() error {
	if e == nil || e.runtime == nil {
		return nil
	}
	return e.runtime.Close()
}
