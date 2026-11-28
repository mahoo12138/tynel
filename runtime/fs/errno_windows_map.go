package rtfs

// classifyWindowsErrno 将 Win32 系统错误码映射为 @tynel/fs 稳定的错误分类码。
// 保留为平台无关纯函数，便于在非 Windows 宿主上直接单测覆盖。
func classifyWindowsErrno(code uintptr) string {
	switch code {
	case 2, 3: // ERROR_FILE_NOT_FOUND, ERROR_PATH_NOT_FOUND
		return "ENOENT"
	case 5, 32: // ERROR_ACCESS_DENIED, ERROR_SHARING_VIOLATION
		return "EACCES"
	case 80, 183: // ERROR_FILE_EXISTS, ERROR_ALREADY_EXISTS
		return "EEXIST"
	case 87, 123, 161: // ERROR_INVALID_PARAMETER, ERROR_INVALID_NAME, ERROR_BAD_PATHNAME
		return "EINVAL"
	case 145: // ERROR_DIR_NOT_EMPTY
		return "ENOTEMPTY"
	case 267: // ERROR_DIRECTORY
		return "ENOTDIR"
	default:
		return ""
	}
}
