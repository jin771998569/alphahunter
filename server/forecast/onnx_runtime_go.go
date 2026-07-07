//go:build onnxruntime

package forecast

import (
	"context"
	"fmt"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

var ortEnv struct {
	once sync.Once
	err  error
}

// onnxRuntime is a fixed-shape float32 classifier/regressor wrapper.
// Output convention for G13.3 v1: [prob_down, prob_up, confidence].
type onnxRuntime struct {
	cfg          RuntimeConfig
	inputTensor  *ort.Tensor[float32]
	outputTensor *ort.Tensor[float32]
	session      *ort.AdvancedSession
	mu           sync.Mutex
}

func NewONNXRuntime(cfg RuntimeConfig) (Runtime, error) {
	if cfg.ArtifactPath == "" {
		return nil, fmt.Errorf("%w: forecast.onnx.artifact_path is empty", ErrRuntimeUnavailable)
	}
	if cfg.SharedLibraryPath != "" {
		ort.SetSharedLibraryPath(cfg.SharedLibraryPath)
	}
	ortEnv.once.Do(func() { ortEnv.err = ort.InitializeEnvironment() })
	if ortEnv.err != nil {
		return nil, fmt.Errorf("%w: initialize onnxruntime: %v", ErrRuntimeUnavailable, ortEnv.err)
	}
	if cfg.InputName == "" {
		cfg.InputName = "features"
	}
	if cfg.OutputName == "" {
		cfg.OutputName = "probabilities"
	}
	if cfg.OutputSize <= 0 {
		cfg.OutputSize = 3
	}
	featureCount := len(cfg.FeatureNames)
	if featureCount == 0 {
		return nil, fmt.Errorf("%w: feature_names is empty", ErrBadFeatureVector)
	}

	inputTensor, err := ort.NewTensor(ort.NewShape(1, int64(featureCount)), make([]float32, featureCount))
	if err != nil {
		return nil, fmt.Errorf("new input tensor: %w", err)
	}
	outputTensor, err := ort.NewEmptyTensor[float32](ort.NewShape(1, int64(cfg.OutputSize)))
	if err != nil {
		inputTensor.Destroy()
		return nil, fmt.Errorf("new output tensor: %w", err)
	}
	session, err := ort.NewAdvancedSession(
		cfg.ArtifactPath,
		[]string{cfg.InputName},
		[]string{cfg.OutputName},
		[]ort.Value{inputTensor},
		[]ort.Value{outputTensor},
		nil,
	)
	if err != nil {
		inputTensor.Destroy()
		outputTensor.Destroy()
		return nil, fmt.Errorf("new onnx session: %w", err)
	}
	return &onnxRuntime{cfg: cfg, inputTensor: inputTensor, outputTensor: outputTensor, session: session}, nil
}

func (r *onnxRuntime) Name() string { return "onnxruntime_go" }

func (r *onnxRuntime) Predict(ctx context.Context, features FeatureVector) (Prediction, error) {
	select {
	case <-ctx.Done():
		return Prediction{}, ctx.Err()
	default:
	}
	if err := ValidateFeatureVector(features, len(r.cfg.FeatureNames)); err != nil {
		return Prediction{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	copy(r.inputTensor.GetData(), features.Values)
	if err := r.session.Run(); err != nil {
		return Prediction{}, err
	}
	out := r.outputTensor.GetData()
	if len(out) < 3 {
		return Prediction{}, fmt.Errorf("%w: output has %d values, want >=3", ErrBadFeatureVector, len(out))
	}
	pred := Prediction{ProbDown: out[0], ProbUp: out[1], Confidence: out[2]}
	if pred.ProbUp >= pred.ProbDown {
		pred.Direction = 1
	} else {
		pred.Direction = -1
	}
	return pred, nil
}

func (r *onnxRuntime) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session != nil {
		r.session.Destroy()
	}
	if r.inputTensor != nil {
		r.inputTensor.Destroy()
	}
	if r.outputTensor != nil {
		r.outputTensor.Destroy()
	}
	return nil
}
