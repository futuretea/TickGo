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
	mu         sync.RWMutex
	byUser     map[string]map[*Client]struct{}
	total      int
	maxPerUser int
	maxTotal   int
}

// New creates an empty wakeup Hub with no connection limits.
func New() *Hub {
	return NewWithLimits(0, 0)
}

// NewWithLimits creates a wakeup Hub enforcing optional per-user and global connection caps (<=0 disables a cap).
func NewWithLimits(maxPerUser, maxTotal int) *Hub {
	if maxPerUser < 0 {
		maxPerUser = 0
	}
	if maxTotal < 0 {
		maxTotal = 0
	}
	return &Hub{
		byUser:     make(map[string]map[*Client]struct{}),
		maxPerUser: maxPerUser,
		maxTotal:   maxTotal,
	}
}

// TryRegister atomically checks per-user and global limits before adding a connected client.
func (h *Hub) TryRegister(userID, deviceID string, cancel context.CancelFunc) (*Client, func(), bool) {
	c := &Client{
		UserID:   userID,
		DeviceID: deviceID,
		Send:     make(chan syncproto.WakeupMessage, 8),
		cancel:   cancel,
	}
	h.mu.Lock()
	if h.maxTotal > 0 && h.total >= h.maxTotal {
		h.mu.Unlock()
		return nil, nil, false
	}
	set := h.byUser[userID]
	if h.maxPerUser > 0 && len(set) >= h.maxPerUser {
		h.mu.Unlock()
		return nil, nil, false
	}
	if set == nil {
		set = make(map[*Client]struct{})
		h.byUser[userID] = set
	}
	set[c] = struct{}{}
	h.total++
	h.mu.Unlock()

	return c, h.makeUnregister(userID, c), true
}

// ActiveCount returns the total number of currently registered WebSocket connections.
func (h *Hub) ActiveCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.total
}

func (h *Hub) makeUnregister(userID string, c *Client) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			if set := h.byUser[userID]; set != nil {
				if _, exists := set[c]; exists {
					delete(set, c)
					h.total--
				}
				if len(set) == 0 {
					delete(h.byUser, userID)
				}
			}
			h.mu.Unlock()
			close(c.Send)
		})
	}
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
