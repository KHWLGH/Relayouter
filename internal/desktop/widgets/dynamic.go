package widgets

import "github.com/yetone/magpie/internal/provider"

var DynamicGoals = []NamedValue{
	{provider.DynamicGoalBalanced, "均衡"}, {provider.DynamicGoalQuality, "质量优先"},
	{provider.DynamicGoalSaver, "节省额度"}, {provider.DynamicGoalSpeed, "速度优先"},
}

var DynamicTiers = []NamedValue{
	{"", "自动"}, {provider.DynamicTierFast, "快速"}, {provider.DynamicTierWorkhorse, "主力"}, {provider.DynamicTierFrontier, "旗舰"},
}
