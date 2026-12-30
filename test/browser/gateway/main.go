// Command gateway runs the shared scripted model gateway for the browser suite. It prints one JSON line with its
// URL and then serves until it is stopped.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"chaski/internal/llmtest"
	"chaski/internal/store"
)

func main() {
	scenario := flag.String("scenario", "smoke", "scripted behavior: smoke, answer, office, office-command, slides, panel, subagent, steer")
	flag.Parse()

	var (
		mu sync.Mutex
		n  int
	)
	gw := llmtest.New(func(req llmtest.Request) llmtest.Reply {
		last := req.Last()
		// A session's warmup request carries only the frozen header and a space; the title request is its own
		// completion. Neither consumes a scripted step.
		if !req.Stream && strings.TrimSpace(last.Content) == "" && len(req.Messages) <= 2 {
			return llmtest.Say("")
		}
		if strings.HasPrefix(last.Content, "Generate a crisp") {
			return llmtest.Say("Browser smoke")
		}
		switch *scenario {
		case "answer":
			return llmtest.Say("Browser answer.")
		case "office":
			mu.Lock()
			n++
			step := n
			mu.Unlock()
			switch step {
			case 1:
				return llmtest.Do("sheet_edit", map[string]any{"path": "Budget.xlsx", "add_sheets": []string{"Budget"}, "append_rows": []map[string]any{{
					"sheet": "Budget", "rows": [][]any{{"Item", "Cost"}, {"Rent", 1200}, {"Power", 90}},
				}}})
			case 3:
				return llmtest.Do("sheet_edit", map[string]any{"path": "Budget.xlsx", "edits": []map[string]any{{"cell": "B2", "value": 1300}}})
			case 2, 4:
				return llmtest.Say("Here is [your budget](Budget.xlsx).")
			case 5:
				return llmtest.Say("It is all in `Budget.xlsx`, and nothing is in `Other.xlsx`.")
			default:
				return llmtest.Say("Done.")
			}
		case "office-command":
			switch {
			case last.Role == "tool":
				return llmtest.Say("Done.")
			case strings.HasSuffix(last.Content, "show me"):
				return llmtest.Do("use_tool", map[string]any{"tool": "office_show", "arguments": map[string]any{"path": "List.csv"}})
			default:
				return llmtest.Do("execute", map[string]any{"command": `printf 'Book,Pages\nEmma,474\n' > List.csv`})
			}
		case "slides":
			switch {
			case last.Role == "tool":
				return llmtest.Say("Here is [your deck](Plan.pptx).")
			case strings.HasSuffix(last.Content, "rename it"):
				return llmtest.Do("slides_edit", map[string]any{"path": "Plan.pptx", "slides": []map[string]any{{"number": 1, "title": "Second title"}}})
			default:
				return llmtest.Do("slides_edit", map[string]any{"path": "Plan.pptx", "slides": []map[string]any{
					{"title": "First title", "subtitle": "A plan", "notes": "Say hello."},
					{"title": "Costs", "text": "- Rent", "chart": map[string]any{"type": "column", "categories": []string{"May", "June"}, "series": []map[string]any{{"name": "Cost", "values": []int{3, 5}}}}},
				}})
			}
		case "panel":
			switch {
			case last.Role == "tool":
				return llmtest.Say("Pick one.")
			case strings.HasSuffix(last.Content, "warmer"):
				return llmtest.Do("use_tool", map[string]any{"tool": "palette_show", "arguments": map[string]any{"colors": []string{"#ff8800"}}})
			case strings.HasSuffix(last.Content, "write notes"):
				return llmtest.Do("execute", map[string]any{"command": "echo from the agent > notes.txt"})
			default:
				return llmtest.Do("use_tool", map[string]any{"tool": "palette_show", "arguments": map[string]any{"colors": []string{"#112233", "</script>"}}})
			}
		case "subagent":
			// Each subagent takes a turn per command, slowly enough for the browser to watch it.
			asked := func(text string) bool {
				return slices.ContainsFunc(req.Messages, func(m store.WireMessage) bool { return m.Role == "user" && strings.HasSuffix(m.Content, text) })
			}
			if !asked("count the files") && !asked("read the notes") {
				if last.Role == "user" && strings.HasSuffix(last.Content, "delegate") {
					return llmtest.Reply{Calls: []llmtest.Call{
						{Name: "subagent", Args: `{"description":"Read notes","task":"read the notes","run_in_background":true}`},
						{Name: "subagent", Args: `{"description":"Count files","task":"count the files"}`},
					}}
				}
				return llmtest.Say("All delegated work is done.")
			}
			results := 0
			for _, m := range req.Messages {
				if m.Role == "tool" {
					results++
				}
			}
			if results < 3 {
				return llmtest.Do("execute", map[string]any{"command": fmt.Sprintf("sleep 2; echo %d", results)})
			}
			return llmtest.Say("Task report.")
		case "steer":
			mu.Lock()
			n++
			step := n
			mu.Unlock()
			if step == 1 {
				return llmtest.Do("execute", map[string]any{"command": "sleep 5"})
			}
			if strings.Contains(last.Content, "make it blue") {
				return llmtest.Say("Blue it is.")
			}
			return llmtest.Say("Nothing was added.")
		case "smoke":
			mu.Lock()
			n++
			step := n
			mu.Unlock()
			switch step {
			case 1:
				// Matches the default "deletes files" approval rule, so the browser sees an approval card.
				return llmtest.Do("execute", map[string]any{"command": "rm -f browser-smoke-missing-file", "approval_reason": "I need to clear a leftover test file."})
			case 2:
				return llmtest.Do("question", map[string]any{
					"questions": []map[string]any{{
						"question": "Which color?", "choices": []string{"Blue", "Green"},
					}},
				})
			default:
				return llmtest.Say("Browser smoke passed.")
			}
		default:
			return llmtest.Say("ok")
		}
	})
	gw.Model = "test-model"

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	url := "http://" + listener.Addr().String()
	raw, _ := json.Marshal(map[string]string{"url": url})
	fmt.Println(string(raw))
	_ = os.Stdout.Sync()
	if err := http.Serve(listener, gw); err != nil {
		log.Fatal(err)
	}
}
