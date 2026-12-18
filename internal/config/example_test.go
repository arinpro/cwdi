package config_test

import (
	"fmt"

	"github.com/arinpro/cwdi/internal/config"
)

func ExampleLoad() {
	env := map[string]string{
		config.EnvAddr:            "127.0.0.1:9091",
		config.EnvShutdownTimeout: "30s",
	}
	cfg, err := config.Load(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(cfg.Addr, cfg.ShutdownTimeout, cfg.LogLevel)
	// Output: 127.0.0.1:9091 30s INFO
}
