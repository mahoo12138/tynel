//go:build !unix && !windows

package rtfs

func errnoCode(error) string {
	return ""
}
