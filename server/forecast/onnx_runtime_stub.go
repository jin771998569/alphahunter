//go:build !onnxruntime

package forecast

import "fmt"

// NewONNXRuntime is the default build's placeholder. The real adapter
// is compiled with `-tags onnxruntime` after github.com/yalue/onnxruntime_go
// and the matching ONNX Runtime shared library are available locally.
func NewONNXRuntime(cfg RuntimeConfig) (Runtime, error) {
	if cfg.Runtime != "" && cfg.Runtime != "onnx" {
		return nil, fmt.Errorf("%w: unsupported runtime %q", ErrRuntimeUnavailable, cfg.Runtime)
	}
	return nil, fmt.Errorf("%w: build with -tags onnxruntime and set forecast.onnx.shared_library_path", ErrRuntimeUnavailable)
}
