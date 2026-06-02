// Package guictl owns the business logic of the AWG Proxy GUI.
//
// All transport concerns (Wails, the embedded HTTP server, Apple Events
// elevation) live in sibling packages. guictl is pure Go so it can be
// unit-tested on every platform, including non-darwin CI.
package guictl
