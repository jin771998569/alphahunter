package initialize

import (
	"go.uber.org/zap"

	"alphahunter/config"
	"alphahunter/global"
	"alphahunter/source/llm"
)

// InitLLMManager wires up the LLM provider registry (Phase G10.0).
//
// Topology is driven by config.llm (see config/config.go LLM block):
// only enabled providers are constructed. If no providers are enabled,
// InitLLMManager returns nil without error — the app still boots, but
// anything that depends on LLM (Phase G10.1+) will refuse to operate.
//
// Order matters: this must run AFTER InitLogger (uses zap) and
// InitConfig (reads global.AH_CONFIG), but is independent of DB /
// Redis / HTTP. Currently called from main.go right after InitConfig
// + InitLogger, parallel to InitSourceManager.
//
// Failure mode: if the LLM block is misconfigured (e.g. default
// references a disabled provider, unknown provider type), we return
// the error and main.go should refuse to start — LLM is a hard
// dependency for Phase G10+ features and silently booting without it
// leads to confusing runtime errors far from the root cause.
func InitLLMManager() (*llm.Manager, error) {
	cfg := llm.Config{
		DefaultProvider: global.AH_CONFIG.LLM.DefaultProvider,
		Providers:       toLLMProviderConfigs(global.AH_CONFIG.LLM.Providers),
	}
	mgr, err := llm.NewManager(cfg, global.AH_LOG)
	if err != nil {
		global.AH_LOG.Error("llm manager init failed", zap.Error(err))
		return nil, err
	}
	global.AH_LLM_MGR = mgr
	return mgr, nil
}

// toLLMProviderConfigs bridges config.LLMProviderConfig → llm.ProviderConfig.
// Kept as a separate function (rather than reusing llm types directly
// in config) so the public config surface can evolve without forcing
// import cycles (config → llm would be a cycle if llm later imports
// config for any reason).
func toLLMProviderConfigs(in []config.LLMProviderConfig) []llm.ProviderConfig {
	out := make([]llm.ProviderConfig, 0, len(in))
	for _, p := range in {
		out = append(out, llm.ProviderConfig{
			Name:    p.Name,
			Type:    p.Type,
			Enabled: p.Enabled,
			BaseURL: p.BaseURL,
			APIKey:  p.APIKey,
			Model:   p.Model,
			Timeout: p.Timeout,
		})
	}
	return out
}