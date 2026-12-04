//go:build !windows

package api

import "github.com/zalando/go-keyring"

func init() { keyring.MockInit() }
