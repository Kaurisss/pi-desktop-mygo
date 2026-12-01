package model

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Context compaction can remove earlier messages. Match the preserved suffix
// backwards against committed responses, using tool IDs when present.
func reasoningHistory(detail Detail) map[int]Event {
	type key struct {
		text, calls string
		kind        byte
	}
	var responses []Event
	var previous []int
	var latest map[key]int
	for _, event := range detail.Events {
		if event.Type == "assistant_message" {
			responses = append(responses, event)
		}
	}
	matched := map[int]Event{}
	cursor := len(responses) - 1
	for i := len(detail.Messages) - 1; i >= 0; i-- {
		message := detail.Messages[i]
		if message.Role != "assistant" {
			continue
		}
		var text strings.Builder
		var ids, names []string
		for _, block := range message.Content {
			switch String(block["type"]) {
			case "text":
				text.WriteString(String(block["text"]))
			case "tool_use":
				ids = append(ids, String(block["id"]))
				names = append(names, String(block["name"]))
			}
		}
		// Normal histories align directly. Build the recovery index only when
		// compaction or a missing response makes a search necessary.
		if cursor >= 0 && responseMatches(responses[cursor], text.String(), ids, names) {
			matched[i] = responses[cursor]
			cursor--
			continue
		}
		if latest == nil {
			latest = make(map[key]int, len(responses))
			previous = make([]int, len(responses))
			for j, event := range responses {
				k := key{text: String(event.Data["text"])}
				if raw, ok := event.Data["tool_call_ids"]; ok {
					k.kind, k.calls = 1, fmt.Sprint(raw)
				} else if raw, ok := event.Data["tool_calls"]; ok {
					k.kind, k.calls = 2, fmt.Sprint(raw)
				}
				prior, ok := latest[k]
				if !ok {
					prior = -1
				}
				previous[j], latest[k] = prior, j
			}
		}
		// The cursor only moves backwards. Prune each signature's index chain
		// once, so the complete match is linear even with duplicate responses.
		best := -1
		for _, k := range []key{{text: text.String()}, {text.String(), callSignature(ids), 1}, {text.String(), callSignature(names), 2}} {
			j, ok := latest[k]
			if !ok {
				continue
			}
			for j > cursor {
				j = previous[j]
			}
			latest[k] = j
			best = max(best, j)
		}
		if best >= 0 {
			matched[i] = responses[best]
			cursor = best - 1
		}
	}
	return matched
}

func responseMatches(event Event, text string, ids, names []string) bool {
	if String(event.Data["text"]) != text {
		return false
	}
	if raw, ok := event.Data["tool_call_ids"]; ok {
		return fmt.Sprint(raw) == callSignature(ids)
	}
	if raw, ok := event.Data["tool_calls"]; ok {
		return fmt.Sprint(raw) == callSignature(names)
	}
	return true
}

func callSignature(calls []string) string {
	if len(calls) == 0 {
		return "[]"
	}
	return fmt.Sprint(calls)
}

func History(detail Detail) []*FeedItem {
	reasoning := reasoningHistory(detail)
	results := map[string]Event{}
	starts := map[string]Event{}
	decisions := map[string]Event{}
	children := map[string]string{}
	persisted := map[string]map[string]any{}
	for _, message := range detail.Messages {
		for _, block := range message.Content {
			if String(block["type"]) == "tool_result" {
				persisted[String(block["tool_use_id"])] = block
			}
		}
	}
	for _, event := range detail.Events {
		id := String(event.Data["call_id"])
		switch event.Type {
		case "tool_call_start":
			starts[id] = event
		case "tool_call_result":
			results[id] = event
		case "approval_decision":
			decisions[id] = event
		case "subagent_start":
			key := id
			if key == "" {
				key = String(event.Data["kind"]) + ":" + String(event.Data["task"])
			}
			children[key] = String(event.Data["child_session_id"])
		}
	}
	items := make([]*FeedItem, 0, len(detail.Messages))
	for i, message := range detail.Messages {
		var attachments []Attachment
		if message.Role == "user" {
			for _, block := range message.Content {
				if String(block["type"]) == "media" {
					raw, _ := json.Marshal(block)
					var file Attachment
					if json.Unmarshal(raw, &file) == nil {
						attachments = append(attachments, file)
					}
				}
			}
		}
		if event, ok := reasoning[i]; ok && String(event.Data["reasoning"]) != "" {
			items = append(items, &FeedItem{ID: fmt.Sprintf("reasoning-%d", event.Seq), Kind: "reasoning", Text: String(event.Data["reasoning"]), EndedAt: Time(event.Timestamp)})
		}
		for j, block := range message.Content {
			id := fmt.Sprintf("%d-%d", detail.MessageOffset+i, j)
			switch String(block["type"]) {
			case "text":
				text := String(block["text"])
				if text != "" {
					kind := message.Role
					if kind == "user" && strings.HasPrefix(text, "<system-reminder>") && strings.Contains(text, "</system-reminder>") {
						kind = "notice"
						text = "系统提示：" + strings.TrimSpace(strings.Replace(strings.TrimPrefix(text, "<system-reminder>"), "</system-reminder>", "", 1))
					}
					items = append(items, &FeedItem{ID: id, EntryID: message.EntryID, Kind: kind, Text: text, Attachments: attachments})
					attachments = nil
				}
			case "tool_use":
				callID := String(block["id"])
				args, _ := block["input"].(map[string]any)
				name := String(block["name"])
				if decision, ok := decisions[callID]; ok && !Bool(decision.Data["granted"]) {
					items = append(items, &FeedItem{ID: id + "-approval", Kind: "approval", Name: name, Args: args})
				}
				result, ok := results[callID]
				output := String(result.Data["output_detail"])
				if output == "" {
					output = String(result.Data["output_preview"])
				}
				messageResult, delivered := persisted[callID]
				if output == "" && delivered {
					output = String(messageResult["content"])
				}
				if errorText := String(result.Data["error"]); errorText != "" && !strings.Contains(output, errorText) {
					if output != "" {
						output += "\n"
					}
					output += errorText
				}
				success := Bool(result.Data["success"])
				if !ok && delivered {
					success = !Bool(messageResult["is_error"])
				}
				var images []Attachment
				if Bool(result.Data["success"]) {
					images = ImageReferences(result.Data["images"])
				}
				child := children[callID]
				if child == "" {
					child = children[String(args["kind"])+":"+String(args["task"])]
				}
				items = append(items, &FeedItem{ID: callID, Kind: "tool", Name: name, Args: args,
					ChildSessionID: child,
					ArtifactID:     String(result.Data["artifact_id"]), Output: output,
					Attachments: images,
					Success:     success, Pending: false, Interrupted: !ok && !delivered,
					StartedAt: Time(starts[callID].Timestamp), EndedAt: Time(result.Timestamp)})
			}
		}
		if len(attachments) > 0 {
			items = append(items, &FeedItem{ID: fmt.Sprintf("%d-media", detail.MessageOffset+i), EntryID: message.EntryID, Kind: "user", Attachments: attachments})
		}
	}
	for _, event := range detail.Events {
		ApplyChildEvent(items, event)
	}
	return items
}

type FeedRow struct {
	ID       string
	Item     *FeedItem
	Tools    []*FeedItem
	Process  []*FeedItem
	Summary  *FeedItem
	Position int
}

// Only successful tool results expose persisted image references. Do not infer
// reads from filenames: failed calls must never display an unread image.
func ImageReferences(raw any) []Attachment {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var files []Attachment
	if json.Unmarshal(encoded, &files) != nil {
		return nil
	}
	var images []Attachment
	for _, file := range files {
		if file.Kind == "image" && len(file.AssetID) == 64 && file.Size > 0 {
			images = append(images, file)
		}
	}
	return images
}

func isTurnBoundary(item *FeedItem) bool {
	if item == nil {
		return true
	}
	return item.Kind == "user" || item.Kind == "notice" || (item.Kind == "approval" && item.ApprovalID != "")
}

func isRowTurnBoundary(row FeedRow) bool {
	return row.Item != nil && isTurnBoundary(row.Item)
}

func groupSegment(seg []*FeedItem, basePos int) []FeedRow {
	if len(seg) == 0 {
		return nil
	}
	end := len(seg)
	for end > 0 && seg[end-1].Kind == "summary" {
		end--
	}
	summaries := seg[end:]
	body := seg[:end]

	var finalAsst *FeedItem
	finalPos := -1
	if len(body) > 0 && body[len(body)-1].Kind == "assistant" {
		finalAsst = body[len(body)-1]
		finalPos = basePos + len(body) - 1
		body = body[:len(body)-1]
	}

	hasProcess := false
	onlyTools := len(body) > 0
	for _, item := range body {
		if item.Kind != "tool" {
			onlyTools = false
		}
		switch item.Kind {
		case "tool", "reasoning", "thinking", "approval":
			hasProcess = true
		}
	}

	var rows []FeedRow
	if len(body) > 0 {
		switch {
		case !hasProcess:
			for i, item := range body {
				rows = append(rows, FeedRow{ID: item.ID, Item: item, Position: basePos + i})
			}
		case len(body) == 1 && body[0].Kind == "thinking" && finalAsst == nil && len(summaries) == 0:
			rows = append(rows, FeedRow{ID: body[0].ID, Item: body[0], Position: basePos})
		case onlyTools && len(summaries) == 0:
			rows = append(rows, FeedRow{ID: body[0].ID, Tools: slices.Clone(body), Position: basePos})
		default:
			var summary *FeedItem
			if len(summaries) > 0 {
				summary = summaries[len(summaries)-1]
				summaries = nil
			}
			rows = append(rows, FeedRow{ID: body[0].ID, Process: slices.Clone(body), Summary: summary, Position: basePos})
		}
	}
	if finalAsst != nil {
		rows = append(rows, FeedRow{ID: finalAsst.ID, Item: finalAsst, Position: finalPos})
	}
	for i, s := range summaries {
		rows = append(rows, FeedRow{ID: s.ID, Item: s, Position: basePos + end + i})
	}
	return rows
}

func GroupFeed(items []*FeedItem) []FeedRow {
	rows := make([]FeedRow, 0, len(items))
	segStart := 0
	flush := func(to int) {
		if segStart < to {
			rows = append(rows, groupSegment(items[segStart:to], segStart)...)
		}
	}
	for i, item := range items {
		if isTurnBoundary(item) {
			flush(i)
			rows = append(rows, FeedRow{ID: item.ID, Item: item, Position: i})
			segStart = i + 1
		}
	}
	flush(len(items))
	return rows
}

// AppendFeed updates only the trailing segment. Shared by history loading and live events.
func AppendFeed(rows []FeedRow, item *FeedItem, position int) []FeedRow {
	if isTurnBoundary(item) {
		return append(rows, FeedRow{ID: item.ID, Item: item, Position: position})
	}
	if len(rows) > 0 && item.Kind == "assistant" {
		last := rows[len(rows)-1]
		if last.Item != nil && (isTurnBoundary(last.Item) ||
			(last.Item.Kind == "assistant" && (len(rows) == 1 || (rows[len(rows)-2].Item != nil && (isTurnBoundary(rows[len(rows)-2].Item) || rows[len(rows)-2].Item.Kind == "assistant"))))) {
			return append(rows, FeedRow{ID: item.ID, Item: item, Position: position})
		}
	}
	split := len(rows)
	for split > 0 && !isRowTurnBoundary(rows[split-1]) {
		split--
	}
	if split == len(rows) {
		return append(rows, groupSegment([]*FeedItem{item}, position)...)
	}
	basePos := rows[split].Position
	var seg []*FeedItem
	var pendingSummary *FeedItem
	for _, row := range rows[split:] {
		switch {
		case row.Process != nil:
			if pendingSummary != nil {
				seg = append(seg, pendingSummary)
				pendingSummary = nil
			}
			seg = append(seg, row.Process...)
			pendingSummary = row.Summary
		case row.Tools != nil:
			if pendingSummary != nil {
				seg = append(seg, pendingSummary)
				pendingSummary = nil
			}
			seg = append(seg, row.Tools...)
		case row.Item != nil:
			seg = append(seg, row.Item)
			if row.Item.Kind == "assistant" && pendingSummary != nil {
				seg = append(seg, pendingSummary)
				pendingSummary = nil
			}
		}
	}
	if pendingSummary != nil {
		seg = append(seg, pendingSummary)
	}
	seg = append(seg, item)
	replaced := groupSegment(seg, basePos)
	out := make([]FeedRow, split, split+len(replaced))
	copy(out, rows[:split])
	return append(out, replaced...)
}
