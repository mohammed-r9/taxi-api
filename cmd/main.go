package main

import (
	"fmt"
	"log"
)

func main() {
	cfg, err := loadEnv()
	if err != nil {
		log.Fatalf("invalid environment: %v", err)
	}

	app := application{
		addr: fmt.Sprintf(":%s", cfg.Port),
		env:  cfg,
	}

	app.mount()
	app.run()
}
