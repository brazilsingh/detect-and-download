//go:build !windows

package engine

import "os"

func makeSparse(*os.File) {}

func markWeb(path, from string) {}
