package initialize

import (
	"go.uber.org/zap"

	"alphahunter/forecast"
	"alphahunter/global"
	"alphahunter/service"
)

// InitForecastService wires the ForecastService (Phase G13.3).
//
// Call order: AFTER InitGorm (needs db for feature extraction + the
// prediction rank read). No dependency on MarketService or the LLM
// Manager — feature extraction reads kline_daily directly.
//
// Runtime selection (config.forecast.runtime):
//   - "static" (default) — deterministic in-process StaticRuntime. Always
//     available; good for dev / smoke / CI where no ONNX artifact exists.
//   - "onnx"             — real ONNX adapter. On the default build (no
//     -tags onnxruntime) NewONNXRuntime returns ErrRuntimeUnavailable, so
//     we log a warning and leave the service disabled (handlers 503)
//     rather than silently falling back to static and lying about the
//     runtime name in API responses.
func InitForecastService() *service.ForecastService {
	fc := global.AH_CONFIG.Forecast
	if !fc.Enabled {
		global.AH_LOG.Info("forecast disabled by config; service not wired")
		return nil
	}
	if global.AH_DB == nil {
		global.AH_LOG.Warn("db not initialized; forecast service disabled")
		return nil
	}

	var (
		rt  forecast.Runtime
		err error
	)
	switch fc.Runtime {
	case "", "static":
		// Neutral deterministic double: flat direction, 50/50 probs.
		rt = forecast.StaticRuntime{Result: forecast.Prediction{
			Direction:  0,
			ProbUp:     0.5,
			ProbDown:   0.5,
			Confidence: 0.5,
		}}
	case "onnx":
		rt, err = forecast.NewONNXRuntime(forecast.RuntimeConfig{
			Runtime:           fc.Runtime,
			ArtifactPath:      fc.ArtifactPath,
			SharedLibraryPath: fc.SharedLibraryPath,
			InputName:         fc.InputName,
			OutputName:        fc.OutputName,
			FeatureNames:      fc.FeatureNames,
			OutputSize:        fc.OutputSize,
		})
		if err != nil {
			global.AH_LOG.Warn("onnx runtime unavailable; forecast service disabled "+
				"(build with -tags onnxruntime and set forecast.artifact_path)",
				zap.Error(err),
			)
			return nil
		}
	default:
		global.AH_LOG.Warn("unknown forecast runtime; forecast service disabled",
			zap.String("runtime", fc.Runtime),
		)
		return nil
	}

	engine, err := forecast.NewEngine(forecast.EngineConfig{
		ModelName:    fc.ModelName,
		Version:      fc.Version,
		Horizon:      fc.Horizon,
		FeatureNames: fc.FeatureNames,
	}, rt)
	if err != nil {
		global.AH_LOG.Warn("forecast engine build failed; service disabled", zap.Error(err))
		return nil
	}

	svc := service.NewForecastService(global.AH_DB, engine, global.AH_LOG)
	global.AH_FORECAST_SVC = svc
	global.AH_LOG.Info("forecast service wired",
		zap.String("phase", "G13.3"),
		zap.String("runtime", engine.RuntimeName()),
		zap.String("model", engine.ModelName()),
		zap.Int("horizon", engine.Horizon()),
	)
	return svc
}
