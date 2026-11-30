package model

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

type Session struct {
	ID           string `json:"session_id"`
	Title        string `json:"title"`
	Workspace    string `json:"workspace"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	Pinned       bool   `json:"pinned"`
	CustomTitle  bool   `json:"custom_title"`
	SessionFile  string `json:"session_file,omitempty"`
	MessageCount int    `json:"message_count,omitempty"`
}

type Model struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	ModelID           string            `json:"modelId"`
	ServiceID         string            `json:"serviceId,omitempty"`
	Provider          string            `json:"provider"`
	Available         bool              `json:"available"`
	SupportsEffort    bool              `json:"supportsEffort"`
	ContextWindow     int               `json:"contextWindow,omitempty"`
	InputCapabilities ModelCapabilities `json:"capabilities"`
}

type ModelPricing struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

type ServiceModel struct {
	ModelID           string            `json:"modelId"`
	Name              string            `json:"name"`
	ContextWindow     int               `json:"contextWindow"`
	MaxOutput         int               `json:"maxOutputTokens"`
	SupportsEffort    bool              `json:"supportsEffort"`
	ParameterCompat   map[string]any    `json:"parameterCompat,omitempty"`
	InputCapabilities ModelCapabilities `json:"capabilities"`
	Pricing           *ModelPricing     `json:"pricing,omitempty"`
}

type Service struct {
	Revision  uint64         `json:"revision,omitempty"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	BaseURL   string         `json:"baseUrl"`
	APIStyle  string         `json:"apiStyle"`
	APIKey    string         `json:"apiKey"`
	HasAPIKey bool           `json:"hasApiKey"`
	Enabled   bool           `json:"enabled"`
	Builtin   bool           `json:"builtin"`
	Models    []ServiceModel `json:"models"`
}

type ModelCapabilities struct {
	Images bool `json:"images"`
	PDF    bool `json:"pdf"`
	Audio  bool `json:"audio"`
	Video  bool `json:"video"`
}

func (c ModelCapabilities) Supports(kind string) bool {
	switch kind {
	case "image":
		return c.Images
	case "pdf":
		return c.PDF
	case "audio":
		return c.Audio
	case "video":
		return c.Video
	}
	return false
}

type Attachment struct {
	AssetID string `json:"asset_id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	MIME    string `json:"mime_type"`
	Size    int    `json:"size"`
}

type Agent struct {
	Revision     uint64   `json:"revision,omitempty"`
	OriginalName string   `json:"originalName,omitempty"`
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Description  string   `json:"description"`
	Instructions string   `json:"instructions"`
	Tools        []string `json:"tools"`
	InheritTools bool     `json:"inheritTools"`
	Builtin      bool     `json:"builtin"`
	Enabled      bool     `json:"enabled"`
}

type Configuration struct {
	Version      uint64    `json:"version,omitempty"`
	Services     []Service `json:"services"`
	Agents       []Agent   `json:"agents"`
	DefaultModel string    `json:"defaultModel"`
}

type Usage struct {
	Input      int  `json:"input_tokens"`
	Output     int  `json:"output_tokens"`
	CacheRead  int  `json:"cache_read_tokens"`
	CacheWrite int  `json:"cache_write_tokens"`
	Available  bool `json:"available"`
}

type UsageSample struct {
	Round             int      `json:"round"`
	Input             int      `json:"input"`
	Output            int      `json:"output"`
	Cached            int      `json:"cached"`
	Available         bool     `json:"available"`
	Seconds           *float64 `json:"seconds"`
	GenerationSeconds *float64 `json:"generationSeconds"`
	FirstTokenSeconds *float64 `json:"firstTokenSeconds"`
	TPS               *float64 `json:"tps"`
	CostUSD           *float64 `json:"costUsd,omitempty"`
}

type Statistics struct {
	ToolCalls    int           `json:"toolCalls"`
	Requests     int           `json:"requests"`
	ModelSeconds float64       `json:"modelSeconds"`
	TPS          *float64      `json:"tps"`
	RequestTPS   *float64      `json:"requestTps"`
	LastTPS      *float64      `json:"lastTps"`
	Samples      []UsageSample `json:"samples"`
	Cost         *float64      `json:"cost"`
}

type Budget struct {
	MaxRounds      int     `json:"max_rounds"`
	MaxTotalTokens int     `json:"max_total_tokens"`
	MaxSeconds     float64 `json:"max_seconds"`
}

type StatusEntry struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type WidgetEntry struct {
	Key       string   `json:"key"`
	Lines     []string `json:"lines"`
	Placement string   `json:"placement,omitempty"`
}

type ProviderAuthInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Configured    bool   `json:"configured"`
	Source        string `json:"source"`
	Label         string `json:"label"`
	IsOAuth       bool   `json:"isOAuth"`
	HasApiKeyAuth bool   `json:"hasApiKeyAuth"`
	HasOAuthAuth  bool   `json:"hasOAuthAuth"`
	OAuthLabel    string `json:"oauthLabel"`
	ModelCount    int    `json:"modelCount"`
}

type PiExtension struct {
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Source   string   `json:"source"`
	Tools    []string `json:"tools"`
	Commands []string `json:"commands"`
}

type PiSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Source      string `json:"source"`
}

type PiPromptTemplate struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

type PiDiagnostic struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Path    string `json:"path"`
}

type PiResources struct {
	Extensions   []PiExtension      `json:"extensions"`
	Skills       []PiSkill          `json:"skills"`
	Prompts      []PiPromptTemplate `json:"prompts"`
	ContextFiles []string           `json:"contextFiles"`
	Diagnostics  []PiDiagnostic     `json:"diagnostics"`
}

type PiConfig struct {
	AgentDir             string             `json:"agentDir"`
	DefaultProvider      string             `json:"defaultProvider"`
	DefaultModel         string             `json:"defaultModel"`
	DefaultThinkingLevel string             `json:"defaultThinkingLevel"`
	AutoCompaction       bool               `json:"autoCompaction"`
	SteeringMode         string             `json:"steeringMode"`
	FollowUpMode         string             `json:"followUpMode"`
	Providers            []ProviderAuthInfo `json:"providers"`
	Resources            PiResources        `json:"resources"`
}

type ExtensionUIOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type ExtensionUIRequest struct {
	ID              string              `json:"id"`
	Method          string              `json:"method"`
	Title           string              `json:"title,omitempty"`
	Message         string              `json:"message,omitempty"`
	Placeholder     string              `json:"placeholder,omitempty"`
	Prefill         string              `json:"prefill,omitempty"`
	Secret          bool                `json:"secret,omitempty"`
	Options         []ExtensionUIOption `json:"options,omitempty"`
	URL             string              `json:"url,omitempty"`
	UserCode        string              `json:"userCode,omitempty"`
	NotifyType      string              `json:"notifyType,omitempty"`
	StatusKey       string              `json:"statusKey,omitempty"`
	StatusText      string              `json:"statusText,omitempty"`
	WidgetKey       string              `json:"widgetKey,omitempty"`
	WidgetLines     []string            `json:"widgetLines,omitempty"`
	WidgetPlacement string              `json:"widgetPlacement,omitempty"`
	Text            string              `json:"text,omitempty"`
}

type State struct {
	ProtocolVersion  int            `json:"protocolVersion"`
	RunID            string         `json:"runId"`
	Running          bool           `json:"running"`
	Compacting       bool           `json:"compacting,omitempty"`
	Phase            string         `json:"phase"`
	Model            string         `json:"model"`
	Provider         string         `json:"provider,omitempty"`
	Effort           string         `json:"effort"`
	AvailableEfforts []string       `json:"availableEfforts,omitempty"`
	SteeringMode     string         `json:"steeringMode,omitempty"`
	FollowUpMode     string         `json:"followUpMode,omitempty"`
	AutoCompaction   bool           `json:"autoCompaction,omitempty"`
	PermissionMode   string         `json:"permissionMode,omitempty"`
	SessionID        string         `json:"sessionId"`
	SessionFile      string         `json:"sessionFile,omitempty"`
	LeafID           string         `json:"leafId,omitempty"`
	TaskPending      bool           `json:"taskPending"`
	Rounds           int            `json:"rounds"`
	ContextTokens    int            `json:"contextTokens"`
	ContextWindow    int            `json:"contextWindow"`
	Branch           string         `json:"branch"`
	Breakdown        map[string]int `json:"contextBreakdown"`
	Usage            *Usage         `json:"usage"`
	Statistics       *Statistics    `json:"statistics"`
	ActiveModel      string         `json:"activeModel"`
	PendingSettings  bool           `json:"pendingSettings"`
	Budget           Budget         `json:"budget"`
	Acceptance       string         `json:"acceptance"`
	AlwaysAllow      []string       `json:"alwaysAllow"`
	StatusItems      []StatusEntry  `json:"statusItems,omitempty"`
	Widgets          []WidgetEntry  `json:"widgets,omitempty"`
}

type Command struct {
	Name    string `json:"name"`
	Usage   string `json:"usage"`
	Summary string `json:"summary"`
	Source  string `json:"source,omitempty"`
}

type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Origin      string `json:"origin"`
	Active      bool   `json:"active"`
}

type Plugin struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Enabled bool     `json:"enabled"`
	Digest  string   `json:"digest"`
	Path    string   `json:"path"`
	Skills  bool     `json:"skills"`
	Agents  bool     `json:"agents"`
	Servers []string `json:"servers"`
}

type Capabilities struct {
	Skills  []Skill  `json:"skills"`
	Plugins []Plugin `json:"plugins"`
	MCP     []struct {
		Name   string `json:"name"`
		Plugin string `json:"plugin"`
	} `json:"mcp"`
	Agents           []string `json:"agents"`
	AgentDefinitions []Agent  `json:"agentDefinitions"`
}

type Discovery struct {
	Servers []struct {
		Server     string  `json:"server"`
		Protocol   *string `json:"protocol"`
		Version    *string `json:"server_version"`
		Error      *string `json:"error"`
		StderrTail string  `json:"stderr_tail,omitempty"`
		LogPath    string  `json:"log_path,omitempty"`
	} `json:"servers"`
	Tools []string `json:"tools"`
}

type Change struct {
	Status    string `json:"status"`
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

type Task struct {
	ID     string `json:"task_id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

type Event struct {
	Seq       int            `json:"seq"`
	Type      string         `json:"type"`
	Timestamp string         `json:"timestamp"`
	Data      map[string]any `json:"data"`
}

type Message struct {
	Role    string           `json:"role"`
	EntryID string           `json:"entry_id,omitempty"`
	Content []map[string]any `json:"content"`
}

type HistoryCursor struct {
	Messages *int64 `json:"messages"`
	Events   *int64 `json:"events"`
}

func (c *HistoryCursor) HasMore() bool { return c != nil && (c.Messages != nil || c.Events != nil) }

type Detail struct {
	Summary       Session        `json:"summary"`
	MessageOffset int            `json:"messageOffset"`
	Cursor        *HistoryCursor `json:"cursor"`
	Messages      []Message      `json:"messages"`
	Events        []Event        `json:"events"`
}

type FeedItem struct {
	ID             string
	EntryID        string
	Kind           string
	Text           string
	Attachments    []Attachment
	Name           string
	Args           map[string]any
	Output         string
	Success        bool
	Pending        bool
	Interrupted    bool
	ApprovalID     string
	GrantRule      string
	CallID         string
	Granted        bool
	Deciding       bool
	Auto           bool
	ChildSessionID string
	ChildProgress  []ChildStep
	ChildStatus    string
	ChildSeq       int
	ChildFinished  bool
	ArtifactID     string
	StartedAt      time.Time
	EndedAt        time.Time
	Tone           string
	Version        uint64
}

type ApprovalRequest struct {
	GrantRule string         `json:"grant_rule"`
	CallID    string         `json:"call_id"`
	ToolName  string         `json:"tool_name"`
	Arguments map[string]any `json:"arguments"`
	Summary   string         `json:"summary"`
}

type RunResult struct {
	ExitReason string `json:"exit_reason"`
	Error      string `json:"error"`
}

type ArtifactPage struct {
	Text       string `json:"text"`
	Content    string `json:"content"`
	Offset     int    `json:"offset"`
	NextOffset *int   `json:"next_offset"`
	Total      int    `json:"total"`
}

func String(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return fmt.Sprint(value)
}

func Number(value any) float64 {
	switch n := value.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(n, 64)
		return f
	}
	return 0
}

func Bool(value any) bool { b, _ := value.(bool); return b }

func Time(value string) time.Time { t, _ := time.Parse(time.RFC3339Nano, value); return t }
