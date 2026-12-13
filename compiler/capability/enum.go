package capability

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// checkEnumDecl 校验 enum 声明：允许 const enum 与常量/运行时计算成员，拒绝计算成员名。
func (c *checker) checkEnumDecl(d *frontend.Declaration) {
	if d.Body != nil {
		for i := range d.Body.Children {
			ch := &d.Body.Children[i]
			switch ch.Kind {
			case "ComputedEnumMember":
				if ch.Name != "" {
					c.report(ch.Start, "cap.unsupported-syntax", "枚举 %s 的成员 %q 缺少合法初始化器", d.Name, ch.Name)
				} else {
					c.report(ch.Start, "cap.unsupported-syntax", "枚举 %s 不支持计算成员名", d.Name)
				}
			default:
				c.report(ch.Start, "cap.unsupported-syntax", "枚举 %s 包含不受支持的声明结构 %s", d.Name, ch.Kind)
			}
		}
	}
	prevEnum := c.currentEnum
	c.currentEnum = d
	for i := range d.EnumMembers {
		if d.EnumMembers[i].Init != nil {
			c.node(d.EnumMembers[i].Init)
		}
	}
	c.currentEnum = prevEnum
}

// resolveEnumRef 解析指向 DeclEnum 的标识符或命名空间成员访问。
func (c *checker) resolveEnumRef(n *frontend.Node) (*frontend.Declaration, bool) {
	if n == nil || n.Target == 0 {
		return nil, false
	}
	if n.Kind != "Identifier" && n.Kind != "PropertyAccessExpression" {
		return nil, false
	}
	decl, ok := c.facts.Declaration(n.Target)
	if !ok || decl.Kind != frontend.DeclEnum {
		return nil, false
	}
	return decl, true
}

// enumMemberRead 检查 Enum.Member 或 ns.Enum.Member 编译期常量成员读取。
func (c *checker) enumMemberRead(n *frontend.Node) bool {
	if n == nil || n.Kind != "PropertyAccessExpression" || n.Op == "?." || n.Name == "" || len(n.Children) != 1 {
		return false
	}
	decl, ok := c.resolveEnumRef(&n.Children[0])
	if !ok {
		return false
	}
	for i := range decl.EnumMembers {
		if decl.EnumMembers[i].Name == n.Name {
			return true
		}
	}
	c.report(n.Start, "cap.unknown-field", "枚举 %s 没有成员 %q", decl.Name, n.Name)
	return true
}
