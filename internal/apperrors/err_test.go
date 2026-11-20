package apperrors

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuthErrTable(t *testing.T) {
	for e := range int(authErrorCount) {
		info := authErrorTable[e]

		require.NotEmpty(t, info.code, "invalid code at %v (%v)", e, authError(e))
		require.NotEmpty(t, info.message, "invalid message at %v (%v)", e, authError(e))
		require.NotZero(t, info.status, "invalid status at %v (%v)", e, authError(e))
	}
}

func TestNetworkErrTable(t *testing.T) {
	for e := range int(networkErrorCount) {
		info := networkErrorTable[e]

		require.NotEmpty(t, info.code, "invalid code at %v (%v)", e, networkError(e))
		require.NotEmpty(t, info.message, "invalid message at %v (%v)", e, networkError(e))
		require.NotZero(t, info.status, "invalid status at %v (%v)", e, networkError(e))
	}
}

func TestEnvErrTable(t *testing.T) {
	for e := range int(envErrorCount) {
		info := envErrorTable[e]

		require.NotEmpty(t, info.code, "invalid code at %v (%v)", e, envError(e))
		require.NotEmpty(t, info.message, "invalid message at %v (%v)", e, envError(e))
		require.NotZero(t, info.status, "invalid status at %v (%v)", e, envError(e))
	}
}

func TestDatabaseErrTable(t *testing.T) {
	for e := range int(dbErrorCount) {
		info := databaseErrorTable[e]

		require.NotEmpty(t, info.code, "invalid code at %v (%v)", e, databaseError(e))
		require.NotEmpty(t, info.message, "invalid message at %v (%v)", e, databaseError(e))
		require.NotZero(t, info.status, "invalid status at %v (%v)", e, databaseError(e))
	}
}

func TestRideErrTable(t *testing.T) {
	for e := range int(rideErrorCount) {
		info := rideErrorTable[e]

		require.NotEmpty(t, info.code, "invalid code at %v (%v)", e, rideError(e))
		require.NotEmpty(t, info.message, "invalid message at %v (%v)", e, rideError(e))
		require.NotZero(t, info.status, "invalid status at %v (%v)", e, rideError(e))
	}
}

func TestOutOfRangeErrorsFallBackTo500(t *testing.T) {
	errs := []AppError{
		authError(authErrorCount),
		networkError(networkErrorCount),
		databaseError(dbErrorCount),
		envError(envErrorCount),
		rideError(rideErrorCount),
	}

	for _, err := range errs {
		require.Equal(t, http.StatusInternalServerError, err.Status())
	}
}
