package stockroot

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// noCurlRouter imitates a chkSvr whose system has only the listed tools. Each
// injected command arrives in run, which returns whether it succeeded.
type noCurlRouter struct {
	tools []string
	run   func(payload string) error
	mu    sync.Mutex
	seen  []string
}

func (r *noCurlRouter) start(t *testing.T) *Client {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				frame := make([]byte, chkRequestSize)
				if _, err := io.ReadFull(conn, frame); err != nil {
					return
				}
				resp := make([]byte, chkResponseSize)
				resp[0] = frame[0]
				payload := cString(frame[1:])
				if frame[0] == 0xe6 {
					copy(resp[0x01:], payload)
					copy(resp[0x81:], "CR_TMOATMF297D1V1.0.0B15")
				} else if !r.exec(t, payload) {
					resp[1] = 0xff
				}
				_, _ = conn.Write(resp)
			}()
		}
	}()
	return testClient(ln.Addr().(*net.TCPAddr).Port)
}

func (r *noCurlRouter) exec(t *testing.T, payload string) bool {
	tool := strings.Fields(strings.TrimPrefix(payload, "x;"))[0]
	r.mu.Lock()
	r.seen = append(r.seen, tool)
	r.mu.Unlock()
	if tool == "type" {
		name := strings.TrimSuffix(strings.TrimPrefix(payload, "x;type "), ";#")
		return slices.Contains(r.tools, name)
	}
	if slices.Contains(r.tools, tool) && r.run != nil {
		if err := r.run(payload); err != nil {
			t.Errorf("router: %v", err)
		}
	}
	return true // a missing or failing download still leaves an empty sh, exit 0
}

// tftpPeer is a small client in the style of BusyBox tftp: it repeats its last
// packet when no answer arrives. lose drops outgoing packets by their number,
// and every packet in dup is sent twice.
type tftpPeer struct {
	conn net.Conn
	lose map[int]bool
	dup  bool
	n    int
	blk  int // block size to ask for, 0 for the standard one
}

func dialTFTP(addr string) (*tftpPeer, error) {
	conn, err := net.Dial("udp4", addr)
	return &tftpPeer{conn: conn}, err
}

func (p *tftpPeer) send(b []byte) {
	p.n++
	if p.lose[p.n] {
		return
	}
	_, _ = p.conn.Write(b)
	if p.dup {
		_, _ = p.conn.Write(b)
	}
}

// exchange sends b until want accepts an answer.
func (p *tftpPeer) exchange(b []byte, want func(op, num uint16) bool) ([]byte, error) {
	buf := make([]byte, 2048)
	for range 100 { // real clients are more patient still
		p.send(b)
		_ = p.conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		for {
			n, err := p.conn.Read(buf)
			if err != nil {
				break
			}
			op, num := binary.BigEndian.Uint16(buf), binary.BigEndian.Uint16(buf[2:])
			if op == tftpERROR {
				return nil, fmt.Errorf("TFTP error %q", buf[4:n])
			}
			if op == tftpOACK && want(tftpACK, 0) {
				return bytes.Clone(buf[2:n]), nil
			}
			if want(op, num) {
				return bytes.Clone(buf[4:n]), nil
			}
		}
	}
	return nil, errors.New("TFTP timeout")
}

func (p *tftpPeer) get(name string) ([]byte, error) {
	packet := append([]byte{0, tftpRRQ}, name+"\x00octet\x00tsize\x000\x00"...)
	var out []byte
	for block := 1; ; block++ {
		body, err := p.exchange(packet, func(op, num uint16) bool { return op == tftpDATA && num == uint16(block) })
		if err != nil {
			return nil, err
		}
		out = append(out, body...)
		packet = tftpPacket(tftpACK, block, nil)
		if len(body) < tftpBlockSize {
			p.send(packet)
			return out, nil
		}
	}
}

func (p *tftpPeer) put(name string, data []byte) error {
	packet := append([]byte{0, tftpWRQ}, name+"\x00octet\x00"...)
	size := tftpBlockSize
	if p.blk > 0 {
		packet = fmt.Appendf(packet, "blksize\x00%d\x00", p.blk)
	}
	for block := 0; ; block++ {
		answer, err := p.exchange(packet, func(op, num uint16) bool { return op == tftpACK && num == uint16(block) })
		if err != nil {
			return err
		}
		if block == 0 && string(answer) == fmt.Sprintf("blksize\x00%d\x00", p.blk) {
			size = p.blk
		}
		if block > 0 && len(packet) < 4+size {
			return nil
		}
		off := block * size
		packet = tftpPacket(tftpDATA, block+1, data[off:min(off+size, len(data))])
	}
}

var (
	tftpGetRe = regexp.MustCompile(`^x;tftp -gl- -ra ([0-9.]+) ([0-9]+)\|sh;#$`)
	tftpPutRe = regexp.MustCompile(`\| tftp \$b -pl- -r([0-9a-f]{32}) ([0-9.]+) ([0-9]+)\n$`)
)

// tftpRun fetches the script like the router and returns output with rc.
func tftpRun(output []byte, rc int, set func(*tftpPeer)) func(string) error {
	return func(payload string) error {
		m := tftpGetRe.FindStringSubmatch(payload)
		if m == nil {
			return fmt.Errorf("unexpected payload %q", payload)
		}
		addr := net.JoinHostPort(m[1], m[2])
		get, err := dialTFTP(addr)
		if err != nil {
			return err
		}
		defer get.conn.Close()
		put, err := dialTFTP(addr)
		if err != nil {
			return err
		}
		defer put.conn.Close()
		if set != nil {
			set(get)
			set(put)
		}
		script, err := get.get("a")
		if err != nil {
			return fmt.Errorf("get: %w", err)
		}
		p := tftpPutRe.FindSubmatch(script)
		if p == nil {
			return fmt.Errorf("unexpected script %q", script)
		}
		if err := put.put(string(p[1]), fmt.Appendf(bytes.Clone(output), "\n%s%d\n", p[1], rc)); err != nil {
			return fmt.Errorf("put: %w", err)
		}
		return nil
	}
}

func TestRunFallsBackToTFTPWithoutCurl(t *testing.T) {
	r := &noCurlRouter{tools: []string{"tftp"}, run: tftpRun([]byte("uid=0(root) gid=0(root)\n"), 0, nil)}
	c := r.start(t)
	rep, err := c.Probe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Root || rep.Firmware != "CR_TMOATMF297D1V1.0.0B15" {
		t.Fatalf("unexpected probe: %+v", rep)
	}
	// Later commands use tftp directly.
	if _, err := c.Run(t.Context(), "id"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"curl", "type", "type", "tftp", "tftp"}; !slices.Equal(r.seen, want) {
		t.Fatalf("router saw %v, want %v", r.seen, want)
	}
}

func TestTFTPTransfersExactOutput(t *testing.T) {
	defer func(d time.Duration) { tftpRetryWait = d }(tftpRetryWait)
	tftpRetryWait = 30 * time.Millisecond
	// 512-byte steps hit the empty last block, and the last size wraps the
	// 16-bit block number.
	long := strings.Repeat("# filler\n", 400)
	for _, tc := range []struct {
		name string
		size int
		set  func(*tftpPeer)
	}{
		{"empty", 0, nil},
		{"full last block", 3*512 - 35, nil},
		{"larger", 200_000, nil},
		{"larger blocks", 200_000, func(p *tftpPeer) { p.blk = 1428 }},
		{"larger full last block", 3*1428 - 35, func(p *tftpPeer) { p.blk = 1428 }},
		{"larger blocks with losses", 40_000, func(p *tftpPeer) { p.blk = 1428; p.lose = map[int]bool{1: true, 2: true, 3: true, 7: true} }},
		{"unusable block size", 20_000, func(p *tftpPeer) { p.blk = 9000 }},
		{"lost packets", 20_000, func(p *tftpPeer) { p.lose = map[int]bool{1: true, 2: true, 4: true, 5: true, 9: true} }},
		{"repeated packets", 20_000, func(p *tftpPeer) { p.dup = true }},
		{"block number wraps", 34 << 20, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := make([]byte, tc.size)
			for i := range want {
				want[i] = byte(i*7 + i>>9)
			}
			r := &noCurlRouter{tools: []string{"tftp"}, run: tftpRun(want, 7, tc.set)}
			var got bytes.Buffer
			c := r.start(t)
			c.cfg.CommandTimeout = time.Minute
			res, err := c.Stream(t.Context(), long+"true", &got)
			if err != nil {
				t.Fatal(err)
			}
			if res.ExitCode != 7 || res.Bytes != int64(tc.size) || !bytes.Equal(got.Bytes(), want) {
				t.Fatalf("got %d bytes, exit %d, want %d bytes", got.Len(), res.ExitCode, tc.size)
			}
		})
	}
}

func TestTFTPScriptSizes(t *testing.T) {
	for size := 500; size < 1100; size += 3 {
		c := &callbackServer{routerIP: net.IPv4(127, 0, 0, 1), script: bytes.Repeat([]byte("s"), size)}
		pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go c.serveTFTP(pc)
		p, err := dialTFTP(pc.LocalAddr().String())
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.get("a"); err != nil || len(got) != size {
			t.Fatalf("size %d: got %d, %v", size, len(got), err)
		}
		_ = p.conn.Close()
		_ = pc.Close()
	}
}

func TestTFTPRejectsOtherFilesAndTokens(t *testing.T) {
	c := &callbackServer{routerIP: net.IPv4(127, 0, 0, 1), script: []byte("s"), token: "right"}
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go c.serveTFTP(pc)
	p, err := dialTFTP(pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer p.conn.Close()
	if _, err := p.get("b"); err == nil {
		t.Fatal("unknown file was served")
	}
	if err := p.put("wrong", nil); err == nil || c.putSeen.Load() != 0 {
		t.Fatal("wrong token was accepted")
	}
	if c.isRouter(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)}) {
		t.Fatal("another host counts as the router")
	}
}

func TestRunWithBusyBoxTFTP(t *testing.T) {
	bb, err := exec.LookPath("busybox")
	if err != nil {
		t.Skip("busybox is not installed")
	}
	if exec.Command(bb, "--list").Run() != nil || exec.Command("sh", "-c", bb+" --list | grep -qx tftp").Run() != nil {
		t.Skip("busybox has no tftp")
	}
	r := &noCurlRouter{tools: []string{"tftp"}, run: func(payload string) error {
		cmd := strings.TrimSuffix(strings.TrimPrefix(payload, "x;"), ";#")
		cmd = strings.Replace(cmd, "|sh", `|(printf 'tftp() { `+bb+` tftp "$@"; }\n'; sed 's#tftp -g -l#`+bb+` &#')|sh`, 1)
		if out, err := exec.Command("/bin/sh", "-c", bb+" "+cmd).CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		return nil
	}}
	c := r.start(t)
	res, err := c.Run(t.Context(), "printf 'hello\\n'; sleep 1; seq 1 20000; exit 7")
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 7 || !strings.HasPrefix(res.Stdout, "hello\n1\n2\n") || !strings.HasSuffix(res.Stdout, "\n20000\n") {
		t.Fatalf("exit %d, %d bytes", res.ExitCode, len(res.Stdout))
	}

	want := bytes.Repeat([]byte("0123456789abcdef"), 1<<19)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "in"), want, 0600); err != nil {
		t.Fatal(err)
	}
	c.cfg.CommandTimeout = time.Minute
	if _, _, _, err := c.UploadFile(t.Context(), filepath.Join(dir, "in"), filepath.Join(dir, "it's out"), nil); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "it's out")); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("copied %d of %d bytes, %v", len(got), len(want), err)
	}
	if _, _, _, err := c.UploadBytes(t.Context(), want, "/no-such-folder/x"); err == nil {
		t.Fatal("a failed copy counts as done")
	}
}

func TestRunNamesMissingOrBlockedDownload(t *testing.T) {
	t.Run("neither curl nor tftp", func(t *testing.T) {
		_, err := (&noCurlRouter{}).start(t).Run(t.Context(), "id")
		if !errors.Is(err, ErrAccessDenied) || !errors.Is(err, errNoCurl) || errors.Is(err, ErrNoCallback) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("tftp blocked", func(t *testing.T) {
		start := time.Now()
		_, err := (&noCurlRouter{tools: []string{"tftp"}}).start(t).Run(t.Context(), "id")
		if !errors.Is(err, ErrNoCallback) || !strings.Contains(err.Error(), "/udp") || time.Since(start) > 3*time.Second {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("output never arrives", func(t *testing.T) {
		defer func(d time.Duration) { tftpResultWait = d }(tftpResultWait)
		tftpResultWait = 50 * time.Millisecond
		r := &noCurlRouter{tools: []string{"tftp"}, run: func(payload string) error {
			m := tftpGetRe.FindStringSubmatch(payload)
			p, err := dialTFTP(net.JoinHostPort(m[1], m[2]))
			if err == nil {
				_, err = p.get("a")
			}
			return err
		}}
		if _, err := r.start(t).Run(t.Context(), "id"); err == nil || errors.Is(err, ErrNoCallback) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestTFTPSendsScriptAndFileTogether(t *testing.T) {
	defer func(d time.Duration) { tftpRetryWait = d }(tftpRetryWait)
	tftpRetryWait = 30 * time.Millisecond
	script, file := bytes.Repeat([]byte("s"), 3000), make([]byte, 100*tftpBlockSize)
	for i := range file {
		file[i] = byte(i*7 + i>>9)
	}
	c := &callbackServer{routerIP: net.IPv4(127, 0, 0, 1), script: script, file: file}
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go c.serveTFTP(pc)
	var wg sync.WaitGroup
	for name, want := range map[string][]byte{tftpScriptName: script, tftpFileName: file} {
		wg.Go(func() {
			p, err := dialTFTP(pc.LocalAddr().String())
			if err != nil {
				t.Error(err)
				return
			}
			defer p.conn.Close()
			p.lose = map[int]bool{2: true, 5: true}
			if got, err := p.get(name); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s: got %d of %d bytes, %v", name, len(got), len(want), err)
			}
		})
	}
	wg.Wait()
}

// silentHTTP accepts connections and closes them without an answer, like port
// 80 of the MF297D B18.
func silentHTTP(t *testing.T) int {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestWebAPIFallsBackToHTTPS(t *testing.T) {
	r := newModeRouter(t, sha256HexUpper)
	var referers []string
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		referers = append(referers, req.Referer())
		r.ServeHTTP(w, req)
	}))
	defer tls.Close()
	redirect := httptest.NewServer(http.RedirectHandler(tls.URL+"/goform/goform_get_cmd_process?cmd=cr_version", http.StatusFound))
	defer redirect.Close()
	port := func(s *httptest.Server) int { return s.Listener.Addr().(*net.TCPAddr).Port }

	c := r.client()
	c.cfg.HTTPPort, c.cfg.HTTPSPort = silentHTTP(t), port(tls)
	if fw, err := c.ReadWebFirmware(t.Context()); err != nil || fw != "CR_TMOATMF297D1V1.0.0B15" {
		t.Fatalf("got %q, %v", fw, err)
	}
	if err := c.EnableFactoryMode(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := c.DisableFactoryMode(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.modes, []string{"1", "0"}) {
		t.Fatalf("modes=%v", r.modes)
	}
	for _, ref := range referers {
		if ref != tls.URL+"/index.html" {
			t.Fatalf("Referer %q", ref)
		}
	}

	c = r.client()
	c.cfg.HTTPPort, c.cfg.HTTPSPort = port(redirect), port(tls)
	if _, err := c.ReadWebFirmware(t.Context()); err != nil || !c.https.Load() {
		t.Fatalf("redirect: https=%v, %v", c.https.Load(), err)
	}

	// Plain HTTP stays in use where it works, and an unreachable router keeps
	// its network error.
	c = r.client()
	c.cfg.HTTPSPort = port(tls)
	if _, err := c.ReadWebFirmware(t.Context()); err != nil || c.https.Load() {
		t.Fatalf("http: https=%v, %v", c.https.Load(), err)
	}
	c.cfg.HTTPPort, c.cfg.HTTPSPort = reserveFreePort(t), reserveFreePort(t)
	_, err := c.ReadWebFirmware(t.Context())
	var netErr net.Error
	if !errors.As(err, &netErr) || !strings.Contains(err.Error(), "HTTPS") || c.https.Load() {
		t.Fatalf("unreachable: https=%v, %v", c.https.Load(), err)
	}
}
