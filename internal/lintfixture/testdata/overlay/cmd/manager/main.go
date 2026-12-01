package main

import (
	_ "net/http"

	_ "github.com/lablup/backend.ai/internal/assembly/user" // want:depguard
	_ "github.com/lablup/backend.ai/internal/manager/app"
)

func main() {}
