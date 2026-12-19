//go:build !windows

package localservices

func detectWindowsSystemProxy() string {
	return ""
}
