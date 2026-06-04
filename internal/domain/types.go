package domain

const (
	RoleStudent  = "student"
	RoleEducator = "educator"
	RoleAdmin    = "admin"

	DefaultDocumentFormat = "prosemirror_json"

	AnalysisVersion = "analysis_2026_04_01"
)

var RequiredReportSections = []string{
	"overview",
	"writing_process_summary",
	"process_playback",
	"editing_time_and_logs",
	"editing_and_rest_chart",
	"copy_paste_events",
	"daily_editing_activity",
	"additions_and_deletions",
	"typing_speed_curve",
	"vocabulary_analysis",
	"vocabulary_first_appearance",
	"version_comparison",
	"reflection_summary",
	"ai_use_context",
}
