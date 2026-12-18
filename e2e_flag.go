//go:build !e2e

package main

// A release build never reads the e2e fixtures.
func init() { e2eBuild = false }
