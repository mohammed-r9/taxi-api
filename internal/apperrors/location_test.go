package apperrors

import (
	"errors"
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHereRecordsCallSite(t *testing.T) {
	_, _, wantLine, _ := runtime.Caller(0)
	err := Here(InvalidToken) // must stay on the line right after runtime.Caller

	loc, ok := LocationOf(err)
	require.True(t, ok)
	require.Contains(t, loc.File, "location_test.go")
	require.Equal(t, wantLine+1, loc.Line)
	require.Equal(t, "github.com/mohammed-r9/taxi-api/internal/apperrors.TestHereRecordsCallSite", loc.Function)
}

func TestHereKeepsErrorBehaviour(t *testing.T) {
	err := Here(RideNotFound)

	require.ErrorIs(t, err, RideNotFound)
	require.Equal(t, RideNotFound.Error(), err.Error())

	appErr, ok := errors.AsType[AppError](err)
	require.True(t, ok)
	require.Equal(t, RideNotFound.Status(), appErr.Status())
	require.Equal(t, RideNotFound.Code(), appErr.Code())
}

func TestHereKeepsOriginalLocation(t *testing.T) {
	inner := Here(InvalidToken)
	innerLoc, _ := LocationOf(inner)

	outer := Here(fmt.Errorf("context: %w", inner))
	outerLoc, ok := LocationOf(outer)

	require.True(t, ok)
	require.Equal(t, innerLoc, outerLoc)
}

func TestHereNil(t *testing.T) {
	require.NoError(t, Here(nil))
}
