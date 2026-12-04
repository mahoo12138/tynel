package sema

import (
	"strconv"
	"strings"
)

// parsePrivateOwnerID 解析 ES 私有成员规范名 `$priv$<ownerID>$<raw>`。
func parsePrivateOwnerID(name string) (int, string, bool) {
	if !strings.HasPrefix(name, "$priv$") {
		return 0, "", false
	}
	rest := name[len("$priv$"):]
	idx := strings.IndexByte(rest, '$')
	if idx <= 0 {
		return 0, "", false
	}
	id, err := strconv.Atoi(rest[:idx])
	if err != nil || id <= 0 {
		return 0, "", false
	}
	return id, rest[idx+1:], true
}

func (c *checker) checkPrivateAccess(start int, propName string) {
	if ownerID, rawName, isPriv := parsePrivateOwnerID(propName); isPriv {
		if c.currentClass != ownerID {
			c.report(start, "sema.private-access", "私有成员 #%s 只能在声明它的类内部访问", rawName)
		}
		return
	}
	if strings.HasPrefix(propName, "#") {
		c.report(start, "sema.private-access", "私有成员 %s 只能在声明它的类内部访问", propName)
	}
}

func (c *checker) hasClassStaticMember(classID int, name string) bool {
	visited := make(map[int]bool)
	curID := classID
	for curID != 0 && !visited[curID] {
		visited[curID] = true
		for _, m := range c.classMembers[curID] {
			if m.Static && m.Name == name {
				return true
			}
		}
		cls := c.classesByID[curID]
		if cls == nil {
			break
		}
		curID = cls.BaseClass
	}
	return false
}
