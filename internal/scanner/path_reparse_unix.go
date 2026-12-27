//go:build !windows

package scanner

func isReparsePoint(string) (bool, error) {
	return false, nil
}
