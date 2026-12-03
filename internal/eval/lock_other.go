//go:build !unix

package eval

import "context"

func acquireEvalLock(_ context.Context, _ string, _ func(string)) (func(), error) {
	return func() {}, nil
}
