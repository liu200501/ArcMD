//go:build !windows && (!linux || android)

package main

func showStartupErrorDialog(title, message string) {}
