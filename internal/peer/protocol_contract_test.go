package peer

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hnasheralneam/chaski-relay/proto"
	"github.com/hnasheralneam/chaski-relay/proto/fixtures"
)

func TestProtocolFixturesDecodeIntoClientTypes(t *testing.T) {
	files, err := fs.Glob(fixtures.FS, "testdata/frames/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no protocol fixtures")
	}
	for _, name := range files {
		name := name
		t.Run(name, func(t *testing.T) {
			data, err := fs.ReadFile(fixtures.FS, name)
			if err != nil {
				t.Fatal(err)
			}
			var frame proto.Frame
			if err := json.Unmarshal(data, &frame); err != nil {
				t.Fatalf("decode %s: %v", name, err)
			}
			if frame.Type == "" {
				t.Fatalf("%s decoded without a type", name)
			}
		})
	}
}

func TestExternalUserIsAvailableToTheClient(t *testing.T) {
	data, err := fs.ReadFile(fixtures.FS, "testdata/frames/ready.json")
	if err != nil {
		t.Fatal(err)
	}
	var frame proto.Frame
	if err := json.Unmarshal(data, &frame); err != nil {
		t.Fatal(err)
	}
	if len(frame.Members) == 0 || frame.Members[0].ExternalUser != "alice@example.org" {
		t.Fatalf("external_user was not decoded: %+v", frame.Members)
	}
}

func TestSendFrameValidatesMessageBeforeQueueing(t *testing.T) {
	id := uuid.New()
	mgr := &Manager{conns: map[uuid.UUID]*serverConn{id: {sendCh: make(chan proto.Frame, 1)}}}

	tooLong := proto.Frame{
		Type:       proto.FrameMessageSend,
		ChannelID:  "general",
		SenderType: "agent",
		Body:       strings.Repeat("a", proto.MaxBodyBytes+1),
	}
	if err := mgr.SendFrame(id, tooLong); err == nil {
		t.Fatal("over-limit message was queued")
	}
	select {
	case frame := <-mgr.conns[id].sendCh:
		t.Fatalf("rejected message was queued: %+v", frame)
	default:
	}

	if err := mgr.SendFrame(id, proto.Frame{
		Type: proto.FrameMessageSend, ChannelID: "general", SenderType: "agent", Body: "  hello  ",
	}); err != nil {
		t.Fatal(err)
	}
	frame := <-mgr.conns[id].sendCh
	if frame.Body != "hello" {
		t.Fatalf("queued body = %q, want trimmed body", frame.Body)
	}
}
