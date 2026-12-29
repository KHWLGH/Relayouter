package widgets

import "strings"

// MaskKindName keeps rule actions, log filters and record details consistent.
// Unknown types include the user's own rule names.
func MaskKindName(kind string) string {
	// These two built-in category IDs are not placeholder types. Uppercase
	// HOME or USERHOST may be custom secret types.
	switch kind {
	case "home":
		return "主目录用户名"
	case "userhost":
		return "用户名与主机名"
	}
	return Fallback(maskKindNames[strings.ToUpper(kind)], kind)
}

var maskKindNames = map[string]string{
	"API_KEY": "API 密钥", "PRIVATE_KEY": "私钥", "TOKEN": "访问令牌", "PASSWORD": "密码", "SECRET": "其他密钥",
	"TERM": "自定义敏感词", "EMAIL": "邮箱", "PHONE": "电话号码", "ID_CARD": "证件号码", "BANK_CARD": "银行卡号",
	"PERSON": "人名", "ADDRESS": "地址", "ACCOUNT": "账号", "USERNAME": "用户名", "HOSTNAME": "主机名",
	"SSN": "美国社会安全号码", "PASSPORT": "护照号", "IBAN": "国际银行账号", "BIRTHDAY": "出生日期",
	"MAC": "MAC 地址", "SERIAL": "设备序列号", "USCC": "统一社会信用代码", "IP": "IP 地址", "BUCKET": "存储桶名称",
	"IMAGE": "图片",
}
