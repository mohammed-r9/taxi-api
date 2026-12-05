package apperrors

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// Location is the place in the source where an error was first recorded.
type Location struct {
	File     string
	Line     int
	Function string
}

func (l Location) String() string {
	return fmt.Sprintf("%s:%d", l.File, l.Line)
}

type locatedError struct {
	err error
	loc Location
}

// Error returns the wrapped error's message unchanged, so the location never
// leaks into API responses.
func (e *locatedError) Error() string { return e.err.Error() }

func (e *locatedError) Unwrap() error { return e.err }

// Here wraps err with the location of the code that called Here. If err
// already carries a location, it is returned as is so the origin is kept.
// Here must be called directly at the return site: calling it through another
// helper records the helper's location instead.
func Here(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*locatedError](err); ok {
		return err
	}

	var pcs [1]uintptr
	runtime.Callers(2, pcs[:]) // skip runtime.Callers and Here
	frame, _ := runtime.CallersFrames(pcs[:]).Next()
	if i := strings.Index(frame.File, "taxi-api"); i != -1 {
		frame.File = frame.File[i:]
	}
	return &locatedError{
		err: err,
		loc: Location{
			File:     frame.File,
			Line:     frame.Line,
			Function: frame.Function,
		},
	}
}

// LocationOf returns the location recorded by Here, if any.
func LocationOf(err error) (Location, bool) {
	if le, ok := errors.AsType[*locatedError](err); ok {
		return le.loc, true
	}
	return Location{}, false
}
