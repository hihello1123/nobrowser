package chat

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"dialup-bbs/internal/terminal"
)

// Message represents a chat or system broadcast event in a room.
type Message struct {
	Room         string
	SenderNick   string
	SenderID     string
	SenderIPHash string
	Body         string
	System       bool
	Timestamp    time.Time
}

// Client represents one active chat participant connected to the Hub.
type Client struct {
	SessionID string
	Nickname  string
	Username  string
	IsGuest   bool
	IPHash    string
	Room      string
	Send      chan Message
}

// ClientSnapshot is a safe read-only view of a chat client.
type ClientSnapshot struct {
	SessionID string
	Nickname  string
	Username  string
	IsGuest   bool
	IPHash    string
	Room      string
}

// RoomSummary reports active room name and member count.
type RoomSummary struct {
	Room  string
	Count int
}

type switchReq struct {
	client  *Client
	newRoom string
	reply   chan struct{}
}

type whoReq struct {
	room  string
	reply chan []ClientSnapshot
}

type roomsReq struct {
	reply chan []RoomSummary
}

type findReq struct {
	room  string
	nick  string
	reply chan *ClientSnapshot
}

// Hub coordinates multi-room real-time chat via a single goroutine and channels.
type Hub struct {
	joinCh       chan *Client
	leaveCh      chan *Client
	switchCh     chan switchReq
	broadcastCh  chan Message
	whoCh        chan whoReq
	roomsCh      chan roomsReq
	findCh       chan findReq
	done         chan struct{}
	privMu       sync.RWMutex
	privateRooms map[string]PrivateRoom
}

// NewHub constructs an unstarted chat Hub. Call Run(ctx) in a goroutine.
func NewHub() *Hub {
	return &Hub{
		joinCh:       make(chan *Client),
		leaveCh:      make(chan *Client),
		switchCh:     make(chan switchReq),
		broadcastCh:  make(chan Message, 64),
		whoCh:        make(chan whoReq),
		roomsCh:      make(chan roomsReq),
		findCh:       make(chan findReq),
		done:         make(chan struct{}),
		privateRooms: make(map[string]PrivateRoom),
	}
}

// Run executes the hub event loop until ctx is canceled.
func (h *Hub) Run(ctx context.Context) {
	defer close(h.done)
	rooms := make(map[string]map[*Client]struct{})

	addClient := func(c *Client) {
		if rooms[c.Room] == nil {
			rooms[c.Room] = make(map[*Client]struct{})
		}
		rooms[c.Room][c] = struct{}{}
	}

	removeClient := func(c *Client) bool {
		members, ok := rooms[c.Room]
		if !ok {
			return false
		}
		if _, exists := members[c]; !exists {
			return false
		}
		delete(members, c)
		if len(members) == 0 {
			delete(rooms, c.Room)
			h.deletePrivateRoomByKey(c.Room)
		}
		return true
	}

	sendRoom := func(msg Message) {
		if msg.Timestamp.IsZero() {
			msg.Timestamp = time.Now()
		}
		members := rooms[msg.Room]
		for c := range members {
			select {
			case c.Send <- msg:
			default:
				// Drop message for stalled client so hub never blocks.
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			return

		case c := <-h.joinCh:
			addClient(c)
			sendRoom(Message{
				Room:      c.Room,
				Body:      c.Nickname + "님이 대화방에 입장했습니다.",
				System:    true,
				Timestamp: time.Now(),
			})

		case c := <-h.leaveCh:
			if removeClient(c) {
				sendRoom(Message{
					Room:      c.Room,
					Body:      c.Nickname + "님이 대화방을 나갔습니다.",
					System:    true,
					Timestamp: time.Now(),
				})
			}

		case req := <-h.switchCh:
			oldRoom := req.client.Room
			if removeClient(req.client) {
				sendRoom(Message{
					Room:      oldRoom,
					Body:      req.client.Nickname + "님이 다른 방으로 이동했습니다.",
					System:    true,
					Timestamp: time.Now(),
				})
			}
			req.client.Room = req.newRoom
			addClient(req.client)
			sendRoom(Message{
				Room:      req.newRoom,
				Body:      req.client.Nickname + "님이 대화방에 입장했습니다.",
				System:    true,
				Timestamp: time.Now(),
			})
			close(req.reply)

		case msg := <-h.broadcastCh:
			sendRoom(msg)

		case req := <-h.whoCh:
			members := rooms[req.room]
			list := make([]ClientSnapshot, 0, len(members))
			for c := range members {
				list = append(list, snapshot(c))
			}
			sort.Slice(list, func(i, j int) bool {
				return list[i].Nickname < list[j].Nickname
			})
			req.reply <- list

		case req := <-h.roomsCh:
			out := make([]RoomSummary, 0, len(rooms))
			for name, members := range rooms {
				if IsPrivateRoomKey(name) {
					continue
				}
				out = append(out, RoomSummary{Room: name, Count: len(members)})
			}
			sort.Slice(out, func(i, j int) bool {
				if out[i].Count != out[j].Count {
					return out[i].Count > out[j].Count
				}
				return out[i].Room < out[j].Room
			})
			req.reply <- out

		case req := <-h.findCh:
			var found *ClientSnapshot
			target := strings.TrimSpace(req.nick)
			for c := range rooms[req.room] {
				if strings.EqualFold(c.Nickname, target) || (c.Username != "" && strings.EqualFold(c.Username, target)) {
					snap := snapshot(c)
					found = &snap
					break
				}
			}
			req.reply <- found
		}
	}
}

func snapshot(c *Client) ClientSnapshot {
	return ClientSnapshot{
		SessionID: c.SessionID,
		Nickname:  c.Nickname,
		Username:  c.Username,
		IsGuest:   c.IsGuest,
		IPHash:    c.IPHash,
		Room:      c.Room,
	}
}

// Join adds a client to its initial Room.
func (h *Hub) Join(c *Client) {
	c.Nickname = terminal.SanitizeLine(c.Nickname, 32)
	if c.Nickname == "" {
		c.Nickname = "익명"
	}
	select {
	case h.joinCh <- c:
	case <-h.done:
	}
}

// Leave removes a client from its current Room.
func (h *Hub) Leave(c *Client) {
	select {
	case h.leaveCh <- c:
	case <-h.done:
	}
}

// SwitchRoom moves a client atomically from its current Room to newRoom.
func (h *Hub) SwitchRoom(c *Client, newRoom string) {
	reply := make(chan struct{})
	select {
	case h.switchCh <- switchReq{client: c, newRoom: newRoom, reply: reply}:
		select {
		case <-reply:
		case <-h.done:
		}
	case <-h.done:
	}
}

// Broadcast queues a message to all clients in msg.Room.
func (h *Hub) Broadcast(msg Message) {
	msg.SenderNick = terminal.SanitizeLine(msg.SenderNick, 32)
	msg.Body = terminal.SanitizeLine(msg.Body, 400)
	if !msg.System && msg.Body == "" {
		return
	}
	select {
	case h.broadcastCh <- msg:
	case <-h.done:
	}
}

// Who returns all participants currently in room.
func (h *Hub) Who(room string) []ClientSnapshot {
	reply := make(chan []ClientSnapshot, 1)
	select {
	case h.whoCh <- whoReq{room: room, reply: reply}:
		select {
		case list := <-reply:
			return list
		case <-h.done:
			return nil
		}
	case <-h.done:
		return nil
	}
}

// Rooms returns active rooms and participant counts.
func (h *Hub) Rooms() []RoomSummary {
	reply := make(chan []RoomSummary, 1)
	select {
	case h.roomsCh <- roomsReq{reply: reply}:
		select {
		case list := <-reply:
			return list
		case <-h.done:
			return nil
		}
	case <-h.done:
		return nil
	}
}

// FindInRoom locates a participant in room by nickname or username.
func (h *Hub) FindInRoom(room, nick string) *ClientSnapshot {
	reply := make(chan *ClientSnapshot, 1)
	select {
	case h.findCh <- findReq{room: room, nick: nick, reply: reply}:
		select {
		case found := <-reply:
			return found
		case <-h.done:
			return nil
		}
	case <-h.done:
		return nil
	}
}
