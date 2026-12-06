package geo

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocationValid(t *testing.T) {
	tests := []struct {
		name string
		loc  Location
		want bool
	}{
		{"origin", Location{Latitude: 0, Longitude: 0}, true},
		{"bounds", Location{Latitude: 90, Longitude: 180}, true},
		{"negative bounds", Location{Latitude: -90, Longitude: -180}, true},
		{"lat too high", Location{Latitude: 90.1, Longitude: 0}, false},
		{"lon too low", Location{Latitude: 0, Longitude: -180.1}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.loc.Valid())
		})
	}
}
