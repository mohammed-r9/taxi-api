package geo

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestH3Cell(t *testing.T) {
	same, err := H3Cell(Location{Latitude: 33.3152, Longitude: 44.3661})
	require.NoError(t, err)

	near, err := H3Cell(Location{Latitude: 33.3153, Longitude: 44.3662})
	require.NoError(t, err)
	require.Equal(t, same, near)

	far, err := H3Cell(Location{Latitude: 33.4, Longitude: 44.5})
	require.NoError(t, err)
	require.NotEqual(t, same, far)
}

func TestDistanceMeters(t *testing.T) {
	a := Location{Latitude: 33.3152, Longitude: 44.3661}
	same := Location{Latitude: 33.3152, Longitude: 44.3661}
	far := Location{Latitude: 33.3252, Longitude: 44.3661}

	require.Less(t, DistanceMeters(a, same), 0.001)
	require.Greater(t, DistanceMeters(a, far), 1000.0)
}
