package hub

import (
	"context"
	"sync"

	"github.com/futuretea/tickgo/internal/syncproto"
)

// Client represents a single authenticated WebSocket connection subscribed to wakeup signals.
type Client struct {
	UserID   string
	DeviceID string
	Send     chan syncproto.WakeupMessage
	cancel   context.CancelFunc
}

// Hub maintains active WebSocket subscribers per user and fans out lightweight sync wakeups.
type Hub struct {
	mu     sync.RWMutex
	byUser map[string]map[*Client]struct{}
}

// New creates an empty wakeup Hub.
func New() *Hub {
	return &Hub{
		byUser: make(map[string]map[*Client]struct{}),
	}
}

// Register adds a connected client and returns it alongside an unregister function.
func (h *Hub) Register(userID, deviceID string, cancel context.CancelFunc) (*Client, func()) {
	c := &Client{
		UserID:   userID,
		DeviceID: deviceID,
		Send:     make(chan syncproto.WakeupMessage, 8),
		cancel:   cancel,
	}
	h.mu.Lock()
	set := h.byUser[userID]
	if set == nil {
		set = make(map[*Client]struct{})
		h.byUser[userID] = set
	}
	set[c] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unregister := func() {
		once.Do(func() {
			h.mu.Lock()
			if set := h.byUser[userID]; set != nil {
				delete(set, c)
				if len(set) == 0 {
					delete(h.byUser, userID)
				}
			}
			h.mu.Unlock()
			close(c.Send)
		})
	}
	return c, unregister
}

// NotifyUser broadcasts a non-blocking sync_needed wakeup to all sibling devices of userID.
func (h *Hub) NotifyUser(userID, excludeDeviceID string, serverSeq int64) {
	msg := syncproto.WakeupMessage{
		Type:      "sync_needed",
		ServerSeq: serverSeq,
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.byUser[userID] {
		if excludeDeviceID != "" && c.DeviceID == excludeDeviceID {
			continue
		}
		select {
		case c.Send <- msg:
		default:
		}
	}
}

// Disconnect terminates active WebSocket connections for userID (filtered by deviceID when non-empty).
func (h *Hub) Disconnect(userID, deviceID string) {
	var cancels []context.CancelFunc
	h.mu.RLock()
	for c := range h.byUser[userID] {
		if deviceID != "" && c.DeviceID != deviceID {
			continue
		}
		if c.cancel != nil {
			cancels = append(cancels, c.cancel)
		}
	}
	h.mu.RUnlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// CloseAll terminates all active WebSocket connections (used on graceful server shutdown).
func (h *Hub) CloseAll() {
	var cancels []context.CancelFunc
	h.mu.RLock()
	for _, set := range h.byUser {
		for c := range set {
			if c.cancel != nil {
				cancels = append(cancels, c.cancel)
			}
		}
	}
	h.mu.RUnlock()
	for _, cancel := range cancels {
		cancel()
	}
}
