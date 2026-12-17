package monitoring

// Counts are source-reported owner states, not inferred incident counts.
// Absent timestamps mean no source reported a reading during that bucket.
type History struct {
	Window string         `json:"window"`
	Start  int64          `json:"start"`
	End    int64          `json:"end"`
	Step   int64          `json:"step"`
	Points []HistoryPoint `json:"points"`
}
type HistoryPoint struct {
	Time        int64 `json:"time"`
	Healthy     int   `json:"healthy"`
	Degraded    int   `json:"degraded"`
	Unavailable int   `json:"unavailable"`
	Unknown     int   `json:"unknown"`
}
