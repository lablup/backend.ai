package main

import (
	_ "github.com/lablup/backend.ai/internal/manager/app" // want:depguard
	_ "github.com/lablup/backend.ai/internal/worker/app"
)

func main() {}
