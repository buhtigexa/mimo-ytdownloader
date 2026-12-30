//go:build !unix

package main

import "context"

func lockOutputDir(context.Context, string) (func(), error) {
	return func() {}, nil
}
