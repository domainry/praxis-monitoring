package monitoring

import (
	"strings"

	identitysdk "github.com/domainry/domainry-identity-sdk"
)

const PermissionSourceOwner = "service:praxis-monitoring"

func PermissionDefinitions() []identitysdk.PermissionDefinition {
	return []identitysdk.PermissionDefinition{
		permissionDefinition(CapabilityOverviewRead, "View monitoring overview", "查看监控概览", "監視概要を表示"),
		permissionDefinition(CapabilityExpertLinkRead, "Open tenant-scoped expert evidence", "打开租户范围专家证据", "テナント範囲の専門エビデンスを開く"),
		permissionDefinition(CapabilityAlertAcknowledge, "Acknowledge alerts", "确认告警", "アラートを確認"),
		permissionDefinition(CapabilityIncidentNote, "Add incident notes", "添加故障备注", "インシデントメモを追加"),
		permissionDefinition(CapabilityMaintenanceManage, "Manage maintenance windows", "管理维护窗口", "メンテナンス期間を管理"),
	}
}

func permissionDefinition(capability, english, chinese, japanese string) identitysdk.PermissionDefinition {
	separator := strings.LastIndexByte(capability, '.')
	resource, operation := capability[:separator], capability[separator+1:]
	return identitysdk.PermissionDefinition{
		PermissionKey: capability, ModuleKey: "monitoring", GroupKey: resource, ResourceKey: resource, OperationKey: operation,
		Label: english, Description: english, Category: "Monitoring Operations", SourceKind: "module_http", GrantMode: "direct", ScopeKind: "none", DefaultLocale: "en",
		I18n: identitysdk.PermissionLocalizedText{
			"en":    {ModuleLabel: "Monitoring", GroupLabel: "Monitoring operations", ResourceLabel: english, OperationLabel: operation, Label: english, Description: english},
			"zh-CN": {ModuleLabel: "监控", GroupLabel: "监控运维", ResourceLabel: chinese, OperationLabel: operation, Label: chinese, Description: chinese},
			"ja":    {ModuleLabel: "監視", GroupLabel: "監視運用", ResourceLabel: japanese, OperationLabel: operation, Label: japanese, Description: japanese},
		},
	}
}
