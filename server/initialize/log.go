package initialize

import (
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"alphahunter/global"
)

// InitLogger builds a Zap logger from global.AH_CONFIG.Log and assigns
// it to global.AH_LOG. Console encoder for dev, JSON for prod.
//
// Output goes to stdout for now; file rotation can be added when the
// Director field is wired up (lumberjack or similar).
func InitLogger() {
	cfg := global.AH_CONFIG.Log

	level := zap.NewAtomicLevel()
	if err := level.UnmarshalText([]byte(cfg.Level)); err != nil {
		level.SetLevel(zap.InfoLevel)
	}

	encCfg := zap.NewProductionEncoderConfig()
	encCfg.EncodeTime = zapcore.ISO8601TimeEncoder
	encCfg.EncodeLevel = zapcore.CapitalLevelEncoder

	var encoder zapcore.Encoder
	if cfg.Format == "json" {
		encoder = zapcore.NewJSONEncoder(encCfg)
	} else {
		encoder = zapcore.NewConsoleEncoder(encCfg)
	}

	core := zapcore.NewCore(encoder, zapcore.AddSync(os.Stdout), level)
	global.AH_LOG = zap.New(core, zap.AddCaller())

	global.AH_LOG.Info("logger initialized",
		zap.String("level", cfg.Level),
		zap.String("format", cfg.Format),
	)
}