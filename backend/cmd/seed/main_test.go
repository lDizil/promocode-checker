package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseFlags(t *testing.T) {
	require.NoError(t, parseFlags(nil))
	require.NoError(t, parseFlags([]string{}))
	require.Error(t, parseFlags([]string{"extra"}))
	require.Error(t, parseFlags([]string{"-unknown"}))
}
