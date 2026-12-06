package testfakes

// SetSize makes the torrent called name report size from now on, as
// deselecting one of its files in qBittorrent does (its "size" is the
// size of the files selected).
func (q *QBit) SetSize(name string, size int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.name == name {
			j.size = size
		}
	}
}
