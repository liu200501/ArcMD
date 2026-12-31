//go:build !unix && !windows

package telemetry

func acquireFileLock(string) (func(), error) {
	return func() {}, nil
}
