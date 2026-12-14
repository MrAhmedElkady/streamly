package broadcast

// A destination that (re)connects in the middle of the stream would start
// on frames that reference a keyframe it never got: FFmpeg then logs
// "non-existing PPS 0 referenced" / "no frame!" until the next keyframe,
// and those errors look like a broken encoder. tsTracker follows the
// encoder's MPEG-TS just enough to start each new connection cleanly: the
// latest PAT and PMT, then the stream from the next video keyframe.

const (
	tsSync   = 0x47
	pidPAT   = 0x0000
	pidNull  = 0x1FFF
	noPID    = -1
	afRandom = 0x40 // adaptation field: random_access_indicator
)

// tsTracker remembers the program tables and the video PID. One fanout
// owns it; it is not safe for concurrent use.
type tsTracker struct {
	pmtPID   int
	videoPID int
	pat, pmt []byte // the latest single-packet tables
}

func newTSTracker() *tsTracker {
	return &tsTracker{pmtPID: noPID, videoPID: noPID}
}

// scan updates the tables from a chunk of whole TS packets and returns the
// offset of the first video keyframe in it, or -1.
func (t *tsTracker) scan(chunk []byte) int {
	key := -1
	for off := 0; off+tsPacket <= len(chunk); off += tsPacket {
		pkt := chunk[off : off+tsPacket]
		if pkt[0] != tsSync {
			continue
		}
		pid := int(pkt[1]&0x1F)<<8 | int(pkt[2])
		start := pkt[1]&0x40 != 0
		switch {
		case pid == pidNull:
		case pid == pidPAT && start:
			t.pat = append(t.pat[:0], pkt...)
			if p := patPMT(pkt); p != noPID {
				t.pmtPID = p
			}
		case pid == t.pmtPID && start:
			t.pmt = append(t.pmt[:0], pkt...)
			t.videoPID = pmtVideo(pkt)
		case pid == t.videoPID && start && key < 0 && randomAccess(pkt):
			key = off
		}
	}
	return key
}

// header is the PAT and PMT to send before a keyframe, or nil while unknown.
func (t *tsTracker) header() []byte {
	if t.pat == nil || t.pmt == nil {
		return nil
	}
	h := make([]byte, 0, 2*tsPacket)
	return append(append(h, t.pat...), t.pmt...)
}

// hasVideo reports whether the program has a video stream to wait for.
func (t *tsTracker) hasVideo() bool { return t.videoPID != noPID }

// psiSection returns the section of a PSI packet (after the pointer field).
func psiSection(pkt []byte) []byte {
	p := 4
	if pkt[3]&0x20 != 0 { // adaptation field
		p += 1 + int(pkt[4])
	}
	if p >= tsPacket {
		return nil
	}
	p += 1 + int(pkt[p]) // pointer field
	if p+3 > tsPacket {
		return nil
	}
	n := int(pkt[p+1]&0x0F)<<8 | int(pkt[p+2])
	end := p + 3 + n
	if end > tsPacket {
		end = tsPacket
	}
	return pkt[p:end]
}

// patPMT returns the PMT PID of the first program in a PAT.
func patPMT(pkt []byte) int {
	s := psiSection(pkt)
	if len(s) < 12 || s[0] != 0x00 {
		return noPID
	}
	// Program loop from byte 8, minus the 4-byte CRC.
	for i := 8; i+4 <= len(s)-4; i += 4 {
		program := int(s[i])<<8 | int(s[i+1])
		if program != 0 { // 0 is the network PID
			return int(s[i+2]&0x1F)<<8 | int(s[i+3])
		}
	}
	return noPID
}

// pmtVideo returns the PID of the first video stream in a PMT.
func pmtVideo(pkt []byte) int {
	s := psiSection(pkt)
	if len(s) < 16 || s[0] != 0x02 {
		return noPID
	}
	infoLen := int(s[10]&0x0F)<<8 | int(s[11])
	for i := 12 + infoLen; i+5 <= len(s)-4; {
		streamType := s[i]
		pid := int(s[i+1]&0x1F)<<8 | int(s[i+2])
		esLen := int(s[i+3]&0x0F)<<8 | int(s[i+4])
		switch streamType {
		case 0x01, 0x02, 0x10, 0x1B, 0x24, 0x33: // MPEG-1/2, MPEG-4, H.264, HEVC, VVC
			return pid
		}
		i += 5 + esLen
	}
	return noPID
}

// randomAccess reports whether a packet carries the random access flag
// (FFmpeg sets it on the first packet of every keyframe).
func randomAccess(pkt []byte) bool {
	return pkt[3]&0x20 != 0 && pkt[4] > 0 && pkt[5]&afRandom != 0
}
