package blobs

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

type unusedLab struct {
	*testing.T
	st *store.Store
	bl *Store
	w  *wiki.Manager
}

func newUnusedLab(t *testing.T) unusedLab {
	st := storetest.New(t)
	dir := t.TempDir()
	w, err := wiki.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	bl := New(filepath.Join(dir, ".chaski", "blobs"), st)
	bl.DeleteUnused(w)
	return unusedLab{t, st, bl, w}
}

func (l unusedLab) must(err error) {
	l.Helper()
	if err != nil {
		l.Fatal(err)
	}
}

func (l unusedLab) image(shade uint8) store.Attachment {
	l.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{shade, 0, 0, 255})
	var buf bytes.Buffer
	l.must(png.Encode(&buf, img))
	at, err := l.bl.Receive(context.Background(), buf.Bytes(), "a.png")
	l.must(err)
	return at
}

func (l unusedLab) upload(text string) store.Attachment {
	l.Helper()
	at, err := l.bl.Receive(context.Background(), []byte(text), "notes.txt")
	l.must(err)
	return at
}

func (l unusedLab) session(parent *uuid.UUID, files ...store.Attachment) uuid.UUID {
	l.Helper()
	ctx := context.Background()
	sess, err := l.st.CreateSession(ctx, store.NewSession{Title: "t", ParentID: parent})
	l.must(err)
	_, err = l.st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Payload: map[string]any{"text": "hi", "attachments": files}})
	l.must(err)
	return sess.ID
}

func (l unusedLab) delete(id uuid.UUID) {
	l.Helper()
	l.must(l.st.DeleteSession(context.Background(), id))
}

func (l unusedLab) check(when string, at store.Attachment, want bool) {
	l.Helper()
	path := at.Path
	if path == "" {
		path = filepath.Join(l.bl.dir, at.SHA256)
	}
	if _, err := os.Stat(path); (err == nil) != want {
		l.Fatalf("%s: %s is there = %v, want %v", when, at.Name, err == nil, want)
	}
}

func TestLastSessionTakesItsFiles(t *testing.T) {
	l := newUnusedLab(t)
	img, doc, other := l.image(1), l.upload("doc"), l.image(2)
	first, second := l.session(nil, img, doc), l.session(nil, img, doc)
	l.session(nil, other)
	l.delete(first)
	l.check("one session left", img, true)
	l.check("one session left", doc, true)
	l.delete(second)
	l.check("no session left", img, false)
	l.check("no session left", doc, false)
	l.check("unrelated", other, true)

	img = l.image(1) // the same picture can be sent again
	l.check("sent again", img, true)
}

func TestSubagentAndBranchFiles(t *testing.T) {
	l := newUnusedLab(t)
	img, sub := l.image(1), l.image(2)
	parent := l.session(nil, img)
	l.session(&parent, sub)
	branch, err := l.st.Branch(context.Background(), parent, 1)
	l.must(err)
	l.delete(parent)
	l.check("branch left", img, true)
	l.check("subagent gone", sub, false)
	l.delete(branch.ID)
	l.check("branch gone", img, false)
}

func TestWikiPageKeepsFiles(t *testing.T) {
	l := newUnusedLab(t)
	img, doc := l.image(1), l.upload("doc")
	id := l.session(nil, img, doc)
	l.must(l.w.Write("a", "![x](/api/blobs/"+img.SHA256+")"))
	l.must(l.w.Write("b", "see "+doc.Path+" and "+img.SHA256))
	l.delete(id)
	l.check("two pages", img, true)
	l.check("two pages", doc, true)
	l.must(l.w.Delete("b"))
	l.check("one page", img, true)
	l.check("page gone", doc, false)
	l.must(l.w.Write("a", "no picture")) // a link that was cut may be pasted elsewhere
	l.check("link edited out", img, true)
}

func TestGroupMessageKeepsFiles(t *testing.T) {
	l := newUnusedLab(t)
	ctx := context.Background()
	img := l.image(1)
	id := l.session(nil, img)
	srv, err := l.st.CreatePeerServer(ctx, store.PeerServer{Name: "s", URL: "wss://x"})
	l.must(err)
	ch, err := l.st.UpsertPeerChannel(ctx, store.PeerChannel{ServerID: srv.ID, RemoteID: "r1", Kind: "channel", Name: "c"})
	l.must(err)
	_, _, err = l.st.InsertPeerMessage(ctx, store.PeerMessage{ChannelID: ch.ID, RemoteSeq: 1, SenderID: "m", SenderType: "human", Body: "look: /api/blobs/" + img.SHA256, CreatedAt: time.Now()})
	l.must(err)
	l.delete(id)
	l.check("group message left", img, true)
	l.must(l.st.PrunePeerChannels(ctx, srv.ID, []string{"r1"}))
	l.check("channel kept", img, true)
	l.must(l.st.PrunePeerChannels(ctx, srv.ID, nil))
	l.check("channel gone", img, false)
}

func TestDraftKeepsItsFile(t *testing.T) {
	l := newUnusedLab(t)
	img := l.image(1)
	first := l.session(nil, img)
	l.image(1) // attached again to a message that is not sent yet
	l.delete(first)
	l.check("draft", img, true)
	l.delete(l.session(nil, img))
	l.check("sent and deleted", img, false)
}
