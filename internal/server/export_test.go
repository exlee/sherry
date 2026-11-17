package server

// Join adds a tab to the hub and returns the function that removes it.
func Join(h *Hub) func() {
	c := &client{send: make(chan []byte, 1), gone: make(chan struct{})}
	h.add(c)

	return func() { h.remove(c) }
}
