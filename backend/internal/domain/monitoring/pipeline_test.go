package monitoring

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPipelineComponentsOmitUnobservedTimestamps(t *testing.T) {
	now := time.Now().UTC()
	pipeline := EmptyPipeline(PipelineNotConfigured, now)
	if err := pipeline.Validate(); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	for _, component := range pipeline.Components {
		body, err := json.Marshal(component)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatal(err)
		}
		if _, present := fields["observed_at"]; present {
			t.Fatalf("unobserved component %s has an observation timestamp", component.Key)
		}
	}
	pipeline.Components[0].ObservedAt = now
	if err := pipeline.Validate(); err == nil {
		t.Fatal("unknown component accepted an observation timestamp")
	}
}
