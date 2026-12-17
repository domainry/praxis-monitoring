package aidiagnosis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

const localRoute = "praxis-alerts-qwen2.5-1.5b"

// A small local model should reason over business facts, not reproduce raw
// signal identifiers. For well-known alerts bound the action to its runbook.
func localPlan(ev domain.AIDiagnosisEvidence) (string, []string) {
	m := map[string]float64{}
	for _, v := range ev.Metrics {
		m[v.Key] = v.Value
	}
	// Alertmanager and direct owner observations describe the same queue
	// with different metric keys. Never classify another owner's queue as reviews.
	code := ev.DiagnosisCode
	if ev.OwnerKey == "guard" && ev.SignalKind == "queue" && (ev.SignalKey == "guard.review_queue" || ev.SignalKey == "review_queue") && (code == "queue.not_converging" || code == "queue.growing") {
		code = "praxisguardreviewqueuestalled"
		if n, ok := m["depth"]; ok {
			m["pending_reviews"] = n
		}
		if age, ok := m["oldest_age_seconds"]; ok {
			m["oldest_seconds"] = age
		}
	}
	switch code {
	case "praxisguardreviewqueuestalled":
		if n, ok := m["pending_reviews"]; ok {
			if n == 0 {
				return "安全复核队列已经清空。", []string{"等待两轮采集后复测，确认积压没有重新出现。"}
			}
			facts := fmt.Sprintf("安全复核队列积压，待人工复核 %.0f 条，等待期间相关消息无法继续处理。", n)
			if age, ok := m["oldest_seconds"]; ok {
				facts += fmt.Sprintf("最早一条已等待 %.1f 小时。", age/3600)
			}
			return facts, []string{"安全管理员打开复核队列，按等待时间从长到短逐条复核。", "安全负责人安排值班审核员优先处理等待最久的记录，逐条确认风险。"}
		}
	case "praxisnodecapacitycritical":
		if m["disk_used_ratio"] >= 0.90 {
			return fmt.Sprintf("节点磁盘使用率 %.1f%%，工作区启动可能受阻。", 100*m["disk_used_ratio"]), []string{"运维人员优先释放可重建的编译缓存，保留数据卷和工作区。", "运维人员为节点数据盘扩容，完成后复测可用空间。"}
		}
	case "praxismonitoringprometheusruleiterationsmissed":
		if n, ok := m["missed_5m"]; ok && n == 0 {
			return "过去五分钟没有新增漏跑。", []string{"保持当前调度间隔，等待告警解除后再复测一次。"}
		}
	case "praxiscontrolcommandqueuestalled":
		if m["creation_queue"] > 0 {
			return "研发环境创建任务积压，用户需要等待环境就绪。", []string{"平台运维先恢复节点接单能力，再重试最早的创建任务，避免重复创建。"}
		}
	}
	if strings.HasSuffix(ev.DiagnosisCode, "evidenceunknown") {
		operation := map[string]string{"identity": "由测试成员完成一次企业单点登录", "llm_gateway": "由模型管理员对已发布路由发起一次短消息试跑，可能产生费用", "secret": "由密钥管理员测试已授权连接的连通性", "console": "由管理员打开控制台并进入一个业务页面", "runtime": "由研发人员在已有工作区发送一条测试消息"}[ev.OwnerKey]
		n, ok := m["slo_samples"]
		if operation != "" && ok && n == 0 && m["observed_instances"] > 0 && m["unavailable_instances"] == 0 {
			return "监控采集成功。缺少近期业务请求样本，无法判断业务是否异常。请勿推断服务宕机。", []string{operation + "，等待两轮采集后复测。", operation + "，若业务成功但仍无样本，由运维修复指标上报。"}
		}
	}
	raw, _ := json.Marshal(ev.Metrics)
	return ev.DiagnosisCode + " " + ev.OwnerKey + " " + string(raw), nil
}

func localRequest(ctx context.Context, endpoint string, ev domain.AIDiagnosisEvidence) (*http.Request, error) {
	facts, choices := localPlan(ev)
	action := map[string]any{"type": "string", "minLength": 6, "maxLength": 90}
	if len(choices) > 0 {
		action["enum"] = choices
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"summary", "action", "confidence"}, "properties": map[string]any{
		"summary": map[string]any{"type": "string", "minLength": 4, "maxLength": 80}, "action": action, "confidence": map[string]any{"type": "number", "enum": []float64{0.3, 0.5, 0.7}}}}
	input, _ := json.Marshal(map[string]any{"观测事实": facts, "可选动作": choices})
	body, err := json.Marshal(map[string]any{"model": localRoute, "temperature": 0, "max_tokens": 210, "response_format": map[string]any{"type": "json_object", "schema": schema}, "messages": []map[string]string{
		{"role": "system", "content": "你是运维人员。只用简体中文。summary 根据事实用一句话概括原因和影响，保留不确定性。action 选择最优先的具体动作。confidence 表示推断把握。不要输出技术标识、命令或链接。"},
		{"role": "user", "content": string(input)}}})
	if err != nil {
		return nil, err
	}
	return http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
}

func localOutput(payload []byte, ev domain.AIDiagnosisEvidence) ([]byte, error) {
	var v struct {
		Summary    string
		Action     string
		Confidence *float64
	}
	if json.Unmarshal(payload, &v) != nil || v.Confidence == nil {
		return nil, domain.ErrInvalidAIDiagnosisOutput
	}
	for _, s := range []string{v.Summary, v.Action} {
		if strings.Contains(s, "_") || strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
			return nil, domain.ErrInvalidAIDiagnosisOutput
		}
	}
	if _, actions := localPlan(ev); len(actions) > 0 && !slices.Contains(actions, v.Action) {
		return nil, domain.ErrInvalidAIDiagnosisOutput
	}
	return json.Marshal(map[string]any{"classification": "inference", "advisory_only": true, "summary": v.Summary, "confidence": *v.Confidence, "evidence_codes": []string{ev.DiagnosisCode}, "suggested_steps": []string{v.Action}, "model": localRoute})
}
