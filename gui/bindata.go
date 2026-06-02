package main

import "embed"

//go:embed all:frontend/dist
var assetBundle embed.FS
