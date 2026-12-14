package chat

import (
	"context"
	"errors"
	"testing"
	"time"
)

func recvMsg(t *testing.T, ch <-chan Message) Message {
	t.Helper()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for chat message")
		return Message{}
	}
}

func TestHub_RoomIsolationSwitchAndLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub()
	go hub.Run(ctx)

	c1 := &Client{SessionID: "s1", Nickname: "앨리스", Username: "alice", IPHash: "h1", Room: "plaza", Send: make(chan Message, 16)}
	c2 := &Client{SessionID: "s2", Nickname: "밥", Username: "bob", IPHash: "h2", Room: "plaza", Send: make(chan Message, 16)}
	c3 := &Client{SessionID: "s3", Nickname: "게스트", IsGuest: true, IPHash: "h3", Room: "ch:dev", Send: make(chan Message, 16)}

	hub.Join(c1)
	_ = recvMsg(t, c1.Send) // c1 join notice

	hub.Join(c2)
	_ = recvMsg(t, c1.Send) // c2 join notice
	_ = recvMsg(t, c2.Send)

	hub.Join(c3)
	_ = recvMsg(t, c3.Send) // c3 join notice in ch:dev

	hub.Broadcast(Message{Room: "plaza", SenderNick: "앨리스", Body: "안녕 광장!"})
	if m := recvMsg(t, c1.Send); m.Body != "안녕 광장!" {
		t.Fatalf("c1 got %q", m.Body)
	}
	if m := recvMsg(t, c2.Send); m.Body != "안녕 광장!" {
		t.Fatalf("c2 got %q", m.Body)
	}
	select {
	case m := <-c3.Send:
		t.Fatalf("c3 in ch:dev should not receive plaza message, got %+v", m)
	case <-time.After(50 * time.Millisecond):
	}

	if who := hub.Who("plaza"); len(who) != 2 {
		t.Fatalf("expected 2 in plaza, got %d", len(who))
	}
	if found := hub.FindInRoom("plaza", "bob"); found == nil || found.IPHash != "h2" {
		t.Fatalf("FindInRoom bob failed: %+v", found)
	}

	hub.SwitchRoom(c2, "ch:dev")
	_ = recvMsg(t, c1.Send) // c2 left plaza
	_ = recvMsg(t, c2.Send) // c2 joined ch:dev
	_ = recvMsg(t, c3.Send) // c2 joined ch:dev

	rooms := hub.Rooms()
	if len(rooms) != 2 {
		t.Fatalf("expected 2 active rooms, got %+v", rooms)
	}

	hub.Leave(c1)
	hub.Leave(c2)
	hub.Leave(c3)
}

func TestHub_SanitizesAnsiEscapes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub()
	go hub.Run(ctx)

	c := &Client{
		SessionID: "s1",
		Nickname:  "\x1b[31m해커\x1b[0m",
		Username:  "hacker",
		IPHash:    "h1",
		Room:      "plaza",
		Send:      make(chan Message, 8),
	}
	hub.Join(c)
	joinMsg := recvMsg(t, c.Send)
	if joinMsg.Body != "해커님이 대화방에 입장했습니다." {
		t.Fatalf("expected sanitized join body, got %q", joinMsg.Body)
	}

	hub.Broadcast(Message{
		Room:       "plaza",
		SenderNick: "\x1b]0;evil\x07해커",
		Body:       "\x1b[2J안녕\u009b[31m하세요",
	})
	m := recvMsg(t, c.Send)
	if m.SenderNick != "해커" || m.Body != "안녕[31m하세요" {
		t.Fatalf("unexpected sanitized chat message: nick=%q body=%q", m.SenderNick, m.Body)
	}
	hub.Leave(c)
}

func TestHub_PrivateRoomsPasswordPrivacyAndAutoCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub()
	go hub.Run(ctx)

	pr, err := hub.CreatePrivateRoom("비밀아지트", "pw123", "앨리스")
	if err != nil || len(pr.Code) != 6 || !pr.HasPassword {
		t.Fatalf("CreatePrivateRoom unexpected: %+v err=%v", pr, err)
	}
	if _, err := hub.VerifyPrivateRoom(pr.Code, "wrong"); !errors.Is(err, ErrWrongRoomPassword) {
		t.Fatalf("expected ErrWrongRoomPassword, got %v", err)
	}
	if _, err := hub.VerifyPrivateRoom(pr.Code, "pw123"); err != nil {
		t.Fatalf("VerifyPrivateRoom valid failed: %v", err)
	}

	c1 := &Client{SessionID: "s1", Nickname: "앨리스", Username: "alice", IPHash: "h1", Room: PrivateRoomKey(pr.Code), Send: make(chan Message, 8)}
	c2 := &Client{SessionID: "s2", Nickname: "밥", Username: "bob", IPHash: "h2", Room: DirectRoomKey(1, 2), Send: make(chan Message, 8)}
	c3 := &Client{SessionID: "s3", Nickname: "광장", Username: "pub", IPHash: "h3", Room: "plaza", Send: make(chan Message, 8)}

	hub.Join(c1)
	_ = recvMsg(t, c1.Send)
	hub.Join(c2)
	_ = recvMsg(t, c2.Send)
	hub.Join(c3)
	_ = recvMsg(t, c3.Send)

	// Public room listing must hide both priv:* and dm:* rooms.
	rooms := hub.Rooms()
	if len(rooms) != 1 || rooms[0].Room != "plaza" {
		t.Fatalf("expected only plaza in public Rooms(), got %+v", rooms)
	}

	// Leaving the last participant in priv:* must auto-delete the secret room.
	hub.Leave(c1)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, exists := hub.GetPrivateRoom(pr.Code); !exists {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, exists := hub.GetPrivateRoom(pr.Code); exists {
		t.Fatalf("expected private room %s to be auto-deleted after last member left", pr.Code)
	}
	hub.Leave(c2)
	hub.Leave(c3)
}
