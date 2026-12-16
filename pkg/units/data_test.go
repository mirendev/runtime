package units

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseData(t *testing.T) {
	tests := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"1024", 1024},
		{" 5k ", 5000},
		{"1MB", 1000000},
		{"8PB", 8 * peta},
		{"-5k", -5000},
		{"9223372036854775807", math.MaxInt64},
		{"9223372036854775k", 9223372036854775000},
		{"-9223372036854775k", -9223372036854775000},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseData(tt.in)
			require.NoError(t, err)
			require.Equal(t, tt.want, got.Bytes().Int64())
		})
	}
}

func TestParseDataOverflow(t *testing.T) {
	for _, in := range []string{
		"9223372036854775807k",
		"-9223372036854775808k",
		"-9223372036854775807k",
		"9223372036854776PB",
		"9999999999PB",
		"10000000000GB",
		"9223372036854775807P",
	} {
		t.Run(in, func(t *testing.T) {
			got, err := ParseData(in)
			require.Error(t, err, "got %v", got)
		})
	}
}
