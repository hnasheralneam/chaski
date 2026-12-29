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
	"strings"
	"sync"

	"chaski/internal/llmtest"
)

func main() {
	scenario := flag.String("scenario", "smoke", "scripted behavior: smoke, answer, office, steer")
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
			default:
				return llmtest.Say("Done.")
			}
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
				return llmtest.Do("execute", map[string]any{"command": "rm -f browser-smoke-missing-file"})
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
