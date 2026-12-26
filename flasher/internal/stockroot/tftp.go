package stockroot

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Some stock firmware, such as that of the MF297D1, has no curl but a
// BusyBox tftp. It then fetches the script and returns the output over TFTP
// (RFC 1350) instead of HTTP.
const (
	tftpScriptName = "a"
	tftpBlockSize  = 512
	tftpMaxBlock   = 1428 // fits one Ethernet frame
	tftpRetries    = 25

	tftpRRQ   = 1
	tftpWRQ   = 2
	tftpDATA  = 3
	tftpACK   = 4
	tftpERROR = 5
	tftpOACK  = 6
)

var (
	tftpRetryWait  = 300 * time.Millisecond
	tftpResultWait = 5 * time.Second
)

func tftpPacket(op, n int, body []byte) []byte {
	p := binary.BigEndian.AppendUint16(nil, uint16(op))
	p = binary.BigEndian.AppendUint16(p, uint16(n))
	return append(p, body...)
}

// tftpPutScript returns the shell line that prepares the upload and the command
// that sends it. Larger blocks need fewer round trips, but not every BusyBox build
// has the option.
func tftpPutScript(name, ip, port string) (setup, put string) {
	return fmt.Sprintf("b=; tftp --help 2>&1 </dev/null | grep -q -- '-b SIZE' && b='-b %d'\n", tftpMaxBlock),
		"tftp $b -pl- -r" + name + " " + ip + " " + port
}

// tftpBlockOption reads the block size (RFC 2348) from the fields after a
// request's file name: the mode, then pairs of option and value.
func tftpBlockOption(fields []string) (int, bool) {
	for i := 1; i+1 < len(fields); i += 2 {
		if strings.EqualFold(fields[i], "blksize") {
			n, err := strconv.Atoi(fields[i+1])
			return n, err == nil && n >= tftpBlockSize && n <= tftpMaxBlock
		}
	}
	return 0, false
}

// serveTFTP answers one download of the script and one upload of the command
// output. Both can overlap, because the router's shell runs the script while
// it still arrives. Other request options are ignored, which the RFC allows.
func (c *callbackServer) serveTFTP(pc net.PacketConn) {
	var (
		getter, putter net.Addr  // router address of each transfer
		block          = 1       // script block being sent
		tries          int       // how often it was sent again
		sendAgain      time.Time // zero unless a script block is unconfirmed
		accept         []byte    // answer to the upload request
		blockSize      = tftpBlockSize
		next           = 1  // output block expected next
		received       bool // the output is complete
	)
	sendScript := func() {
		off := (block - 1) * tftpBlockSize
		_, _ = pc.WriteTo(tftpPacket(tftpDATA, block, c.script[off:min(off+tftpBlockSize, len(c.script))]), getter)
		sendAgain = time.Now().Add(tftpRetryWait)
	}
	same := func(a, b net.Addr) bool { return b != nil && a.String() == b.String() }
	buf := make([]byte, 2048)
	for {
		_ = pc.SetReadDeadline(sendAgain)
		n, from, err := pc.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			if tries++; tries > tftpRetries {
				sendAgain = time.Time{}
			} else {
				sendScript()
			}
			continue
		}
		// Windows reports a closed router port as a read error here.
		if err != nil || n < 4 || !c.isRouter(from) {
			continue
		}
		reply := func(p []byte) { _, _ = pc.WriteTo(p, from) }
		fail := func(msg string) { reply(append(tftpPacket(tftpERROR, 0, []byte(msg)), 0)) }
		op, num, body := int(binary.BigEndian.Uint16(buf)), binary.BigEndian.Uint16(buf[2:]), buf[4:n]

		switch {
		case op == tftpRRQ || op == tftpWRQ:
			fields := strings.Split(string(buf[2:n]), "\x00")
			name := fields[0]
			switch {
			case op == tftpRRQ && name == tftpScriptName && c.getSeen.CompareAndSwap(0, 1):
				getter = from
				sendScript()
			case op == tftpRRQ && same(from, getter):
				// A repeated request: the timer sends the block again.
			case op == tftpWRQ && name == c.token && c.putSeen.CompareAndSwap(0, 1):
				putter = from
				accept = tftpPacket(tftpACK, 0, nil)
				if size, ok := tftpBlockOption(fields[1:]); ok {
					blockSize = size
					accept = fmt.Appendf([]byte{0, tftpOACK}, "blksize\x00%d\x00", size)
				}
				reply(accept)
			case op == tftpWRQ && same(from, putter):
				if next == 1 {
					reply(accept)
				}
			default:
				fail("not available")
			}
		case op == tftpACK && same(from, getter) && !sendAgain.IsZero() && num == uint16(block):
			if block*tftpBlockSize > len(c.script) {
				sendAgain = time.Time{} // the router has the whole script
				continue
			}
			block++
			tries = 0
			sendScript()
		case op == tftpDATA && same(from, putter) && !received && num == uint16(next):
			if err := c.receive(body); err != nil {
				c.finish(nil, err)
				fail("local output write failed")
				return
			}
			next++
			if len(body) < blockSize {
				received = true
				c.finish(c.finishOutput())
			}
			reply(tftpPacket(tftpACK, int(num), nil))
		case op == tftpDATA && same(from, putter) && num == uint16(next-1):
			// Our confirmation got lost.
			reply(tftpPacket(tftpACK, int(num), nil))
		case op == tftpERROR && same(from, putter) && !received:
			c.finish(nil, fmt.Errorf("router stopped the TFTP transfer: %q", strings.TrimRight(string(body), "\x00")))
			return
		}
	}
}
