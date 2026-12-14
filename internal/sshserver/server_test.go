package sshserver_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"dialup-bbs/internal/bbs"
	"dialup-bbs/internal/chat"
	"dialup-bbs/internal/moderation"
	"dialup-bbs/internal/sshserver"
	"dialup-bbs/internal/store"
	"golang.org/x/crypto/ssh"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitForText(t *testing.T, buf *syncBuffer, substr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), substr) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q; output so far:\n%s", substr, buf.String())
}

type sshTestClient struct {
	client *ssh.Client
	sess   *ssh.Session
	inW    io.WriteCloser
	out    *syncBuffer
}

func dialTestClient(t *testing.T, addr string) *sshTestClient {
	return dialTestClientWithKey(t, addr, nil)
}

func dialTestClientWithKey(t *testing.T, addr string, signer ssh.Signer) *sshTestClient {
	t.Helper()
	kbAuth := ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
		return make([]string, len(questions)), nil
	})
	var authMethods []ssh.AuthMethod
	if signer != nil {
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	authMethods = append(authMethods, kbAuth)

	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:            "tester",
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         3 * time.Second,
	})
	if err != nil {
		t.Fatalf("ssh.Dial: %v", err)
	}

	sess, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		t.Fatalf("NewSession: %v", err)
	}

	inW, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		_ = client.Close()
		t.Fatalf("StdinPipe: %v", err)
	}

	out := &syncBuffer{}
	sess.Stdout = out
	sess.Stderr = out

	if err := sess.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{}); err != nil {
		_ = sess.Close()
		_ = client.Close()
		t.Fatalf("RequestPty: %v", err)
	}
	if err := sess.Shell(); err != nil {
		_ = sess.Close()
		_ = client.Close()
		t.Fatalf("Shell: %v", err)
	}

	return &sshTestClient{client: client, sess: sess, inW: inW, out: out}
}

func (c *sshTestClient) send(t *testing.T, s string) {
	t.Helper()
	if _, err := io.WriteString(c.inW, s); err != nil {
		t.Fatalf("write %q: %v", s, err)
	}
}

func (c *sshTestClient) closeAll() {
	_ = c.sess.Close()
	_ = c.client.Close()
}

func TestSSHServer_EndToEndChannelsPostsAndLiveChat(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "e2e.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	limiter := moderation.NewRateLimiter()
	app := bbs.NewApp(st, hub, limiter, bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		OperatorContact: "admin@test.local",
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)

	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	// Client 1: Register alice, create channel "retro", write post, pin notice, enter channel chat.
	c1 := dialTestClient(t, addr.String())
	defer c1.closeAll()

	waitForText(t, c1.out, "CONNECT 56000", 3*time.Second)
	waitForText(t, c1.out, "로그인 ID", 3*time.Second)

	c1.send(t, "join\r")
	waitForText(t, c1.out, "희망 ID", 3*time.Second)
	c1.send(t, "alice\r")
	waitForText(t, c1.out, "비밀번호", 3*time.Second)
	c1.send(t, "pass1234\r")
	waitForText(t, c1.out, "닉네임", 3*time.Second)
	c1.send(t, "앨리스\r")
	waitForText(t, c1.out, "DIALUP-BBS", 3*time.Second)

	c1.send(t, "3\r")
	waitForText(t, c1.out, "채널 ID", 3*time.Second)
	c1.send(t, "retro\r")
	waitForText(t, c1.out, "채널 이름", 3*time.Second)
	c1.send(t, "레트로갤\r")
	waitForText(t, c1.out, "한 줄 소개", 3*time.Second)
	c1.send(t, "레트로 이야기\r")
	waitForText(t, c1.out, "지금 바로 입장하시겠습니까?", 3*time.Second)
	c1.send(t, "y\r")
	waitForText(t, c1.out, "[채널: 레트로갤]", 3*time.Second)

	c1.send(t, "w\r")
	waitForText(t, c1.out, "제목 >>", 3*time.Second)
	c1.send(t, "첫 글입니다\r")
	waitForText(t, c1.out, "본문을 입력하세요", 3*time.Second)
	c1.send(t, "반갑습니다\r")
	c1.send(t, ".\r")
	waitForText(t, c1.out, "게시글이 등록되었습니다", 3*time.Second)

	// Seeded welcome post in notice is #1, so alice's post is #2.
	c1.send(t, "/notice 2\r")
	waitForText(t, c1.out, "공지로 고정했습니다", 3*time.Second)

	c1.send(t, "chat\r")
	waitForText(t, c1.out, "레트로갤 (/retro) 대화방", 3*time.Second)

	// Client 2: Check policy screen, then quick guest login (bare Enter), jump to retro, read post, comment, join live chat.
	c2 := dialTestClient(t, addr.String())
	defer c2.closeAll()

	waitForText(t, c2.out, "로그인 ID", 3*time.Second)
	c2.send(t, "policy\r")
	waitForText(t, c2.out, "개인정보처리방침", 3*time.Second)
	c2.send(t, "\r")
	waitForText(t, c2.out, "로그인 ID", 3*time.Second)

	c2.send(t, "\r")
	waitForText(t, c2.out, "사용할 닉네임", 3*time.Second)
	c2.send(t, "\r")
	waitForText(t, c2.out, "DIALUP-BBS", 3*time.Second)

	c2.send(t, "go retro\r")
	waitForText(t, c2.out, "[채널: 레트로갤]", 3*time.Second)
	waitForText(t, c2.out, "첫 글입니다", 3*time.Second)

	c2.send(t, "2\r")
	waitForText(t, c2.out, "반갑습니다", 3*time.Second)

	c2.send(t, "c\r")
	waitForText(t, c2.out, "댓글 내용 >>", 3*time.Second)
	c2.send(t, "오 반가워요\r")
	waitForText(t, c2.out, "댓글이 등록되었습니다", 3*time.Second)

	c2.send(t, "b\r")
	waitForText(t, c2.out, "[retro] >>", 3*time.Second)

	c2.send(t, "chat\r")
	waitForText(t, c2.out, "레트로갤 (/retro) 대화방", 3*time.Second)

	c2.send(t, "hello from guest\r")
	waitForText(t, c1.out, "hello from guest", 3*time.Second)

	// Both clients exit cleanly.
	c2.send(t, "/leave\r")
	waitForText(t, c2.out, "[retro] >>", 3*time.Second)
	c2.send(t, "x\r")
	waitForText(t, c2.out, "NO CARRIER", 3*time.Second)
	if err := c2.sess.Wait(); err != nil {
		t.Fatalf("c2 sess.Wait: %v", err)
	}

	c1.send(t, "/leave\r")
	waitForText(t, c1.out, "[retro] >>", 3*time.Second)
	c1.send(t, "x\r")
	waitForText(t, c1.out, "NO CARRIER", 3*time.Second)
	if err := c1.sess.Wait(); err != nil {
		t.Fatalf("c1 sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func newTestSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("NewSignerFromKey: %v", err)
	}
	return signer
}

func TestSSHServer_SSHKeyAutoLoginAndDeviceLink(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "keys.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	pc1Key := newTestSigner(t)
	pc2Key := newTestSigner(t)

	// 1. PC 1 joins -> current PC is auto-bound -> issue 1-time link code via 6 -> 4 -> code.
	c1 := dialTestClientWithKey(t, addr.String(), pc1Key)
	waitForText(t, c1.out, "PC SSH 키 감지됨", 3*time.Second)
	c1.send(t, "join\r")
	waitForText(t, c1.out, "희망 ID", 3*time.Second)
	c1.send(t, "devuser\r")
	waitForText(t, c1.out, "비밀번호", 3*time.Second)
	c1.send(t, "pass1234\r")
	waitForText(t, c1.out, "닉네임", 3*time.Second)
	c1.send(t, "개발자\r")
	waitForText(t, c1.out, "현재 PC 자동 등록됨", 3*time.Second)

	c1.send(t, "6\r")
	waitForText(t, c1.out, "4. 기기(PC) 관리", 3*time.Second)
	c1.send(t, "4\r")
	waitForText(t, c1.out, "내 기기(PC) 관리", 3*time.Second)
	c1.send(t, "code\r")
	waitForText(t, c1.out, "연동 코드:", 3*time.Second)

	re := regexp.MustCompile(`연동 코드: ([A-Z2-9]{4}-[A-Z2-9]{4})`)
	matches := re.FindStringSubmatch(c1.out.String())
	if len(matches) != 2 {
		t.Fatalf("failed to parse link code from output:\n%s", c1.out.String())
	}
	linkCode := matches[1]

	c1.send(t, "b\r")
	waitForText(t, c1.out, "설정 >>", 3*time.Second)
	c1.send(t, "b\r")
	waitForText(t, c1.out, "선택 >>", 3*time.Second)
	c1.send(t, "x\r")
	waitForText(t, c1.out, "NO CARRIER", 3*time.Second)
	_ = c1.sess.Wait()
	c1.closeAll()

	// 2. PC 1 reconnects -> auto-logged in without password!
	c1Re := dialTestClientWithKey(t, addr.String(), pc1Key)
	waitForText(t, c1Re.out, "SSH 키 자동 로그인", 3*time.Second)
	waitForText(t, c1Re.out, "@devuser", 3*time.Second)
	c1Re.send(t, "x\r")
	waitForText(t, c1Re.out, "NO CARRIER", 3*time.Second)
	_ = c1Re.sess.Wait()
	c1Re.closeAll()

	// 3. PC 2 connects -> enters link <code> -> bound to devuser and logged in.
	c2 := dialTestClientWithKey(t, addr.String(), pc2Key)
	waitForText(t, c2.out, "PC SSH 키 감지됨", 3*time.Second)
	c2.send(t, "link "+linkCode+"\r")
	waitForText(t, c2.out, "PC 연동 완료!", 3*time.Second)
	waitForText(t, c2.out, "@devuser", 3*time.Second)
	c2.send(t, "x\r")
	waitForText(t, c2.out, "NO CARRIER", 3*time.Second)
	_ = c2.sess.Wait()
	c2.closeAll()

	// 4. PC 2 reconnects -> also auto-logged in!
	c2Re := dialTestClientWithKey(t, addr.String(), pc2Key)
	waitForText(t, c2Re.out, "SSH 키 자동 로그인", 3*time.Second)
	c2Re.send(t, "x\r")
	waitForText(t, c2Re.out, "NO CARRIER", 3*time.Second)
	_ = c2Re.sess.Wait()
	c2Re.closeAll()

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_BruteForceLockoutAndDisconnect(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "brute.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.RegisterUser("target", "realpass1", "타겟"); err != nil {
		t.Fatalf("RegisterUser: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold:    3,
		BanHours:           24,
		IntroDelay:         0,
		AuthGuard:          moderation.NewAuthGuard(0),
		AuthBackoffEnabled: false,
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	c := dialTestClient(t, addr.String())
	defer c.closeAll()

	waitForText(t, c.out, "로그인 ID", 3*time.Second)
	for i := 1; i <= 4; i++ {
		c.send(t, "target\r")
		waitForText(t, c.out, "비밀번호 >>", 3*time.Second)
		c.send(t, "wrongpass\r")
		waitForText(t, c.out, "인증 실패", 3*time.Second)
	}

	// 5th attempt triggers security lockout and forced NO CARRIER disconnect.
	c.send(t, "target\r")
	waitForText(t, c.out, "비밀번호 >>", 3*time.Second)
	c.send(t, "wrongpass\r")
	waitForText(t, c.out, "[보안 잠금]", 3*time.Second)
	waitForText(t, c.out, "NO CARRIER", 3*time.Second)
	if err := c.sess.Wait(); err != nil {
		t.Fatalf("sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_LoginAndLogoutFlow(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "auth.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	c := dialTestClient(t, addr.String())
	defer c.closeAll()

	waitForText(t, c.out, "로그인 ID", 3*time.Second)
	c.send(t, "join\r")
	waitForText(t, c.out, "희망 ID", 3*time.Second)
	c.send(t, "bob\r")
	waitForText(t, c.out, "비밀번호", 3*time.Second)
	c.send(t, "pass1234\r")
	waitForText(t, c.out, "닉네임", 3*time.Second)
	c.send(t, "밥\r")
	waitForText(t, c.out, "DIALUP-BBS", 3*time.Second)

	c.send(t, "logout\r")
	waitForText(t, c.out, "로그아웃되었습니다", 3*time.Second)
	waitForText(t, c.out, "로그인 ID", 3*time.Second)

	// Enter as guest, then sign in via `login` command from main menu.
	c.send(t, "\r")
	waitForText(t, c.out, "사용할 닉네임", 3*time.Second)
	c.send(t, "\r")
	waitForText(t, c.out, "| login |", 3*time.Second)

	c.send(t, "login\r")
	waitForText(t, c.out, "회원 ID >>", 3*time.Second)
	c.send(t, "bob\r")
	waitForText(t, c.out, "비밀번호 >>", 3*time.Second)
	c.send(t, "pass1234\r")
	waitForText(t, c.out, "환영합니다, 밥 (@bob)님!", 3*time.Second)

	c.send(t, "x\r")
	waitForText(t, c.out, "NO CARRIER", 3*time.Second)
	if err := c.sess.Wait(); err != nil {
		t.Fatalf("sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_MemberEditAndDeletePostComment(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "editdel.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	c := dialTestClient(t, addr.String())
	defer c.closeAll()

	waitForText(t, c.out, "로그인 ID", 3*time.Second)
	c.send(t, "join\r")
	waitForText(t, c.out, "희망 ID", 3*time.Second)
	c.send(t, "editor\r")
	waitForText(t, c.out, "비밀번호", 3*time.Second)
	c.send(t, "pass1234\r")
	waitForText(t, c.out, "닉네임", 3*time.Second)
	c.send(t, "에디터\r")
	waitForText(t, c.out, "DIALUP-BBS", 3*time.Second)

	c.send(t, "go free\r")
	waitForText(t, c.out, "[채널: 자유갤러리]", 3*time.Second)

	c.send(t, "w\r")
	waitForText(t, c.out, "제목 >>", 3*time.Second)
	c.send(t, "원래 제목\r")
	waitForText(t, c.out, "본문을 입력하세요", 3*time.Second)
	c.send(t, "원래 본문\r")
	c.send(t, ".\r")
	waitForText(t, c.out, "#2 게시글이 등록되었습니다", 3*time.Second)

	c.send(t, "2\r")
	waitForText(t, c.out, "내 글: e(수정) | d(삭제)", 3*time.Second)

	c.send(t, "e\r")
	waitForText(t, c.out, "새 제목", 3*time.Second)
	c.send(t, "바뀐 제목\r")
	waitForText(t, c.out, "새 본문을 입력하세요", 3*time.Second)
	c.send(t, "바뀐 본문\r")
	c.send(t, ".\r")
	waitForText(t, c.out, "게시글이 수정되었습니다", 3*time.Second)
	waitForText(t, c.out, "수정됨:", 3*time.Second)
	waitForText(t, c.out, "바뀐 본문", 3*time.Second)

	c.send(t, "c\r")
	waitForText(t, c.out, "댓글 내용 >>", 3*time.Second)
	c.send(t, "첫 댓글\r")
	waitForText(t, c.out, "댓글이 등록되었습니다", 3*time.Second)

	c.send(t, "ec 1\r")
	waitForText(t, c.out, "새 댓글 내용", 3*time.Second)
	c.send(t, "고친 댓글\r")
	waitForText(t, c.out, "댓글이 수정되었습니다", 3*time.Second)
	waitForText(t, c.out, "고친 댓글", 3*time.Second)
	waitForText(t, c.out, "(수정됨)", 3*time.Second)

	c.send(t, "dc 1\r")
	waitForText(t, c.out, "[1] 댓글이 삭제되었습니다", 3*time.Second)

	c.send(t, "d\r")
	waitForText(t, c.out, "정말 삭제하시겠습니까?", 3*time.Second)
	c.send(t, "y\r")
	waitForText(t, c.out, "#2 게시글이 삭제되었습니다", 3*time.Second)

	c.send(t, "x\r")
	waitForText(t, c.out, "NO CARRIER", 3*time.Second)
	if err := c.sess.Wait(); err != nil {
		t.Fatalf("sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_WindowResizeRedrawsLayout(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "resize.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	c := dialTestClient(t, addr.String())
	defer c.closeAll()

	waitForText(t, c.out, "로그인 ID", 3*time.Second)
	c.send(t, "\r")
	waitForText(t, c.out, "사용할 닉네임", 3*time.Second)
	c.send(t, "\r")
	waitForText(t, c.out, "화면: 80 cols", 3*time.Second)

	// Send narrow mobile portrait resize (height=16, width=38) and verify compact status bar.
	if err := c.sess.WindowChange(16, 38); err != nil {
		t.Fatalf("WindowChange narrow: %v", err)
	}
	waitForText(t, c.out, "38c", 3*time.Second)

	// Send SSH window-change (height=32, width=120) and verify live redraw.
	if err := c.sess.WindowChange(32, 120); err != nil {
		t.Fatalf("WindowChange: %v", err)
	}
	waitForText(t, c.out, "화면: 120 cols", 3*time.Second)

	c.send(t, "x\r")
	waitForText(t, c.out, "NO CARRIER", 3*time.Second)
	if err := c.sess.Wait(); err != nil {
		t.Fatalf("sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_MainPlazaFeedAndDirectRead(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "plaza_feed.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ch, err := st.GetChannelBySlug("dev")
	if err != nil {
		t.Fatalf("GetChannelBySlug dev: %v", err)
	}
	u, err := st.RegisterUser("poster", "pass1234", "포스터")
	if err != nil {
		t.Fatalf("RegisterUser: %v", err)
	}
	pHot, err := st.CreatePost(ch.ID, &u.ID, "포스터(@poster)", "hash-p", "광장 인기글 제목", "인기글 본문 내용입니다.")
	if err != nil {
		t.Fatalf("CreatePost pHot: %v", err)
	}
	if _, err := st.CreateComment(pHot.ID, &u.ID, "포스터(@poster)", "hash-p", "첫 댓글"); err != nil {
		t.Fatalf("CreateComment pHot: %v", err)
	}
	pRecent, err := st.CreatePost(ch.ID, &u.ID, "포스터(@poster)", "hash-p", "광장 최신글 제목", "최신글 본문 내용입니다.")
	if err != nil {
		t.Fatalf("CreatePost pRecent: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	c := dialTestClient(t, addr.String())
	defer c.closeAll()

	waitForText(t, c.out, "로그인 ID", 3*time.Second)
	c.send(t, "\r")
	waitForText(t, c.out, "사용할 닉네임", 3*time.Second)
	c.send(t, "\r")

	waitForText(t, c.out, "[인기 게시글]", 3*time.Second)
	waitForText(t, c.out, "광장 인기글 제목", 3*time.Second)
	waitForText(t, c.out, "[최신 게시글]", 3*time.Second)
	waitForText(t, c.out, "광장 최신글 제목", 3*time.Second)

	// Open popular post directly via #<id>.
	c.send(t, fmt.Sprintf("#%d\r", pHot.ID))
	waitForText(t, c.out, "인기글 본문 내용입니다.", 3*time.Second)

	// Return to Main Plaza and open recent post via read <id>.
	c.send(t, "b\r")
	waitForText(t, c.out, "광장 최신글 제목", 3*time.Second)

	c.send(t, fmt.Sprintf("read %d\r", pRecent.ID))
	waitForText(t, c.out, "최신글 본문 내용입니다.", 3*time.Second)

	c.send(t, "t\r")
	waitForText(t, c.out, "[ DIALUP-BBS ]", 3*time.Second)

	c.send(t, "x\r")
	waitForText(t, c.out, "NO CARRIER", 3*time.Second)
	if err := c.sess.Wait(); err != nil {
		t.Fatalf("sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_SecurityHardening_SingleSessionAndSanitization(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "sec.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	c := dialTestClient(t, addr.String())
	defer c.closeAll()

	waitForText(t, c.out, "로그인 ID", 3*time.Second)

	// Opening a second concurrent SSH session channel on the same connection must be rejected.
	if second, err := c.client.NewSession(); err == nil {
		_ = second.Close()
		t.Fatalf("expected second concurrent session on same SSH connection to be rejected")
	}

	// Verify ANSI/OSC sequences in stored post are sanitized cleanly while sess1 works normally.
	ch, err := st.GetChannelBySlug("dev")
	if err != nil {
		t.Fatalf("GetChannelBySlug dev: %v", err)
	}
	p, err := st.CreatePost(ch.ID, nil, "\x1b[31m유저\x1b[0m", "hash-sec", "\x1b]0;evil\x07보안제목", "본문\x1b[2J안전")
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if p.Title != "보안제목" || p.Body != "본문안전" || p.AuthorNick != "유저" {
		t.Fatalf("expected sanitized post fields, got %+v", p)
	}

	c.send(t, "\r")
	waitForText(t, c.out, "사용할 닉네임", 3*time.Second)
	c.send(t, "\r")
	waitForText(t, c.out, "[ DIALUP-BBS ]", 3*time.Second)
	c.send(t, "x\r")
	waitForText(t, c.out, "NO CARRIER", 3*time.Second)
	if err := c.sess.Wait(); err != nil {
		t.Fatalf("sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_LikesSearchMyAndDirectMessages(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "core_plus.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	alice, err := st.RegisterUser("alice", "pass1234", "앨리스")
	if err != nil {
		t.Fatalf("RegisterUser alice: %v", err)
	}
	if _, err := st.RegisterUser("bob", "pass1234", "밥"); err != nil {
		t.Fatalf("RegisterUser bob: %v", err)
	}
	ch, err := st.GetChannelBySlug("dev")
	if err != nil {
		t.Fatalf("GetChannelBySlug dev: %v", err)
	}
	p, err := st.CreatePost(ch.ID, &alice.ID, "앨리스(@alice)", "hash-a", "핵심기능 검색테스트", "본문 키워드 유니콘입니다.")
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	// 1. Bob logs in, searches globally, likes post, sends DM to alice.
	cb := dialTestClient(t, addr.String())
	defer cb.closeAll()

	waitForText(t, cb.out, "로그인 ID", 3*time.Second)
	cb.send(t, "bob\r")
	waitForText(t, cb.out, "비밀번호 >>", 3*time.Second)
	cb.send(t, "pass1234\r")
	waitForText(t, cb.out, "[ DIALUP-BBS ]", 3*time.Second)

	cb.send(t, "find 유니콘\r")
	waitForText(t, cb.out, "전체 게시글 검색", 3*time.Second)
	waitForText(t, cb.out, "핵심기능 검색테스트", 3*time.Second)

	cb.send(t, fmt.Sprintf("#%d\r", p.ID))
	waitForText(t, cb.out, "본문 키워드 유니콘입니다.", 3*time.Second)

	cb.send(t, "u\r")
	waitForText(t, cb.out, "추천했습니다! (★1)", 3*time.Second)

	cb.send(t, "t\r")
	waitForText(t, cb.out, "[인기 게시글]", 3*time.Second)

	cb.send(t, "msg alice 안녕 앨리스\r")
	waitForText(t, cb.out, "@alice 님에게 쪽지(#1)를 보냈습니다.", 3*time.Second)

	cb.send(t, "x\r")
	waitForText(t, cb.out, "NO CARRIER", 3*time.Second)
	if err := cb.sess.Wait(); err != nil {
		t.Fatalf("bob sess.Wait: %v", err)
	}

	// 2. Alice logs in, sees unread DM notice, checks `my`, opens DM #1.
	ca := dialTestClient(t, addr.String())
	defer ca.closeAll()

	waitForText(t, ca.out, "로그인 ID", 3*time.Second)
	ca.send(t, "alice\r")
	waitForText(t, ca.out, "비밀번호 >>", 3*time.Second)
	ca.send(t, "pass1234\r")
	waitForText(t, ca.out, "새 쪽지 1건(dm)", 3*time.Second)

	ca.send(t, "my\r")
	waitForText(t, ca.out, "[내가 쓴 글]", 3*time.Second)
	waitForText(t, ca.out, "핵심기능 검색테스트", 3*time.Second)

	ca.send(t, "dm\r")
	waitForText(t, ca.out, "1:1 쪽지함 : 받은 쪽지함", 3*time.Second)
	ca.send(t, "1\r")
	waitForText(t, ca.out, "안녕 앨리스", 3*time.Second)

	ca.send(t, "b\r")
	waitForText(t, ca.out, "미확인 0건", 3*time.Second)

	ca.send(t, "x\r")
	waitForText(t, ca.out, "NO CARRIER", 3*time.Second)
	if err := ca.sess.Wait(); err != nil {
		t.Fatalf("alice sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_PrivateRoomAndDirectLiveChat(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "private_chat.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.RegisterUser("alice", "pass1234", "앨리스"); err != nil {
		t.Fatalf("RegisterUser alice: %v", err)
	}
	if _, err := st.RegisterUser("bob", "pass1234", "밥"); err != nil {
		t.Fatalf("RegisterUser bob: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	// 1. Alice creates a password-protected private room via `room`.
	ca := dialTestClient(t, addr.String())
	defer ca.closeAll()
	waitForText(t, ca.out, "로그인 ID", 3*time.Second)
	ca.send(t, "alice\r")
	waitForText(t, ca.out, "비밀번호 >>", 3*time.Second)
	ca.send(t, "pass1234\r")
	waitForText(t, ca.out, "[ DIALUP-BBS ]", 3*time.Second)

	ca.send(t, "room\r")
	waitForText(t, ca.out, "비밀방 초대코드 입력", 3*time.Second)
	ca.send(t, "\r")
	waitForText(t, ca.out, "비밀방 이름", 3*time.Second)
	ca.send(t, "비밀모임\r")
	waitForText(t, ca.out, "비밀번호 (Enter=비밀번호 없음) >>", 3*time.Second)
	ca.send(t, "secret99\r")
	waitForText(t, ca.out, "[비밀방 초대코드:", 3*time.Second)

	codeRe := regexp.MustCompile(`\[비밀방 초대코드: ([A-Z0-9]{6})\]`)
	matches := codeRe.FindStringSubmatch(ca.out.String())
	if len(matches) != 2 {
		t.Fatalf("failed to parse invite code from output:\n%s", ca.out.String())
	}
	inviteCode := matches[1]

	// 2. Bob tries wrong password first, then joins with correct password and chats.
	cb := dialTestClient(t, addr.String())
	defer cb.closeAll()
	waitForText(t, cb.out, "로그인 ID", 3*time.Second)
	cb.send(t, "bob\r")
	waitForText(t, cb.out, "비밀번호 >>", 3*time.Second)
	cb.send(t, "pass1234\r")
	waitForText(t, cb.out, "[ DIALUP-BBS ]", 3*time.Second)

	cb.send(t, fmt.Sprintf("room %s\r", inviteCode))
	waitForText(t, cb.out, "비밀방 비밀번호 >>", 3*time.Second)
	cb.send(t, "wrongpw\r")
	waitForText(t, cb.out, "비밀번호가 올바르지 않습니다", 3*time.Second)

	cb.send(t, fmt.Sprintf("room %s\r", inviteCode))
	waitForText(t, cb.out, "비밀방 비밀번호 >>", 3*time.Second)
	cb.send(t, "secret99\r")
	waitForText(t, cb.out, "[대화:비밀방] >>", 3*time.Second)

	cb.send(t, "비밀방 접속 성공!\r")
	waitForText(t, ca.out, "비밀방 접속 성공!", 3*time.Second)

	// 3. Switch to 1:1 direct live room between Alice and Bob.
	ca.send(t, "/join @bob\r")
	waitForText(t, ca.out, "1:1 대화방 (@alice", 3*time.Second)

	cb.send(t, "/leave\r")
	waitForText(t, cb.out, "선택 >>", 3*time.Second)
	cb.send(t, "chat @alice\r")
	waitForText(t, cb.out, "[대화:1:1대화] >>", 3*time.Second)

	cb.send(t, "단둘이 실시간 채팅!\r")
	waitForText(t, ca.out, "단둘이 실시간 채팅!", 3*time.Second)

	ca.send(t, "/exit\r")
	waitForText(t, ca.out, "NO CARRIER", 3*time.Second)
	cb.send(t, "/exit\r")
	waitForText(t, cb.out, "NO CARRIER", 3*time.Second)

	if err := ca.sess.Wait(); err != nil {
		t.Fatalf("ca sess.Wait: %v", err)
	}
	if err := cb.sess.Wait(); err != nil {
		t.Fatalf("cb sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_ModerationFilterAndOwnerAdminDashboard(t *testing.T) {
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "ssh_host_key")
	dbPath := filepath.Join(tmpDir, "owner_admin.db")

	hostKey, err := sshserver.LoadOrCreateHostKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.RegisterUser("admin", "pass1234", "총관리자"); err != nil {
		t.Fatalf("RegisterUser admin: %v", err)
	}
	if _, err := st.RegisterUser("other", "pass1234", "일반회원"); err != nil {
		t.Fatalf("RegisterUser other: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := chat.NewHub()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		ReportThreshold: 3,
		BanHours:        24,
		IntroDelay:      0,
		AdminUsers:      []string{"admin", "other"}, // Single-owner enforcement keeps only "admin".
		AuthGuard:       moderation.NewAuthGuard(0),
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "test-secret", app.HandleSession)
	srv.SetMaxConnsPerIP(0)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	// 1. Verify "other" does not receive admin privileges.
	co := dialTestClient(t, addr.String())
	defer co.closeAll()
	waitForText(t, co.out, "로그인 ID", 3*time.Second)
	co.send(t, "other\r")
	waitForText(t, co.out, "비밀번호 >>", 3*time.Second)
	co.send(t, "pass1234\r")
	waitForText(t, co.out, "[ DIALUP-BBS ]", 3*time.Second)
	co.send(t, "0\r")
	waitForText(t, co.out, "서버 운영자 전용 메뉴입니다", 3*time.Second)
	co.send(t, "x\r")
	waitForText(t, co.out, "NO CARRIER", 3*time.Second)
	_ = co.sess.Wait()

	// 2. Owner logs in, opens menu `0`, adds blocked spam term `도박사이트`.
	ca := dialTestClient(t, addr.String())
	defer ca.closeAll()
	waitForText(t, ca.out, "로그인 ID", 3*time.Second)
	ca.send(t, "admin\r")
	waitForText(t, ca.out, "비밀번호 >>", 3*time.Second)
	ca.send(t, "pass1234\r")
	waitForText(t, ca.out, "0. [운영자 전용 관리 페이지]", 3*time.Second)

	ca.send(t, "0\r")
	waitForText(t, ca.out, "운영자(@admin) 전용 관리 페이지", 3*time.Second)
	ca.send(t, "2\r")
	waitForText(t, ca.out, "스팸 금칙어 / 자동 필터 관리", 3*time.Second)
	ca.send(t, "add 도박사이트 불법홍보\r")
	waitForText(t, ca.out, "도박사이트", 3*time.Second)
	ca.send(t, "b\r")
	waitForText(t, ca.out, "운영자(@admin) 전용 관리 페이지", 3*time.Second)
	ca.send(t, "b\r")
	waitForText(t, ca.out, "[ DIALUP-BBS ]", 3*time.Second)

	// 3. Guest tests PII auto-block, spam blocklist, duplicate flood guard, and owner live kick.
	cg := dialTestClient(t, addr.String())
	defer cg.closeAll()
	waitForText(t, cg.out, "로그인 ID", 3*time.Second)
	cg.send(t, "\r")
	waitForText(t, cg.out, "사용할 닉네임", 3*time.Second)
	cg.send(t, "피해자\r")
	waitForText(t, cg.out, "[ DIALUP-BBS ]", 3*time.Second)

	cg.send(t, "go dev\r")
	waitForText(t, cg.out, "[dev] >>", 3*time.Second)

	// Attempt posting mobile phone number -> PII block.
	cg.send(t, "w\r")
	waitForText(t, cg.out, "제목 >>", 3*time.Second)
	cg.send(t, "연락처 공유\r")
	cg.send(t, "전화 010-1234-5678 주세요\r.\r")
	waitForText(t, cg.out, "개인정보(휴대폰 번호)가 감지되어 등록할 수 없습니다", 3*time.Second)

	// Attempt posting blocked spam term with space evasion -> spam block.
	cg.send(t, "w\r")
	waitForText(t, cg.out, "제목 >>", 3*time.Second)
	cg.send(t, "광고글\r")
	cg.send(t, "도 박 사 이 트 접속\r.\r")
	waitForText(t, cg.out, "금지된 스팸 키워드가 포함되어 있습니다", 3*time.Second)

	// Post clean message, then try identical duplicate comment twice.
	cg.send(t, "w\r")
	waitForText(t, cg.out, "제목 >>", 3*time.Second)
	cg.send(t, "정상 글\r")
	cg.send(t, "정상 본문입니다\r.\r")
	waitForText(t, cg.out, "#2 게시글이 등록되었습니다", 3*time.Second)

	cg.send(t, "2\r")
	waitForText(t, cg.out, "정상 본문입니다", 3*time.Second)
	cg.send(t, "c\r")
	waitForText(t, cg.out, "댓글 내용 >>", 3*time.Second)
	cg.send(t, "첫 번째 정상 댓글\r")
	waitForText(t, cg.out, "댓글이 등록되었습니다", 3*time.Second)

	cg.send(t, "c\r")
	waitForText(t, cg.out, "댓글 내용 >>", 3*time.Second)
	cg.send(t, "첫 번째 정상 댓글\r")
	waitForText(t, cg.out, "동일한 내용을 연속으로 입력할 수 없습니다", 3*time.Second)

	// Owner opens live sessions (0 -> 5) and kicks guest session.
	ca.send(t, "0\r")
	waitForText(t, ca.out, "운영자(@admin) 전용 관리 페이지", 3*time.Second)
	ca.send(t, "5\r")
	waitForText(t, ca.out, "실시간 접속자 관리", 3*time.Second)
	waitForText(t, ca.out, "피해자", 3*time.Second)

	sidRe := regexp.MustCompile(`\[(s-\d+)\]\s+피해자`)
	sidMatches := sidRe.FindStringSubmatch(ca.out.String())
	if len(sidMatches) != 2 {
		t.Fatalf("failed to parse victim session ID from output:\n%s", ca.out.String())
	}
	ca.send(t, fmt.Sprintf("kick %s\r", sidMatches[1]))
	waitForText(t, ca.out, "접속을 강제 종료했습니다", 3*time.Second)

	// Victim session should terminate promptly after kick.
	doneWait := make(chan error, 1)
	go func() {
		doneWait <- cg.sess.Wait()
	}()
	select {
	case <-doneWait:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected kicked guest session to close promptly")
	}

	ca.send(t, "b\r")
	waitForText(t, ca.out, "운영자(@admin) 전용 관리 페이지", 3*time.Second)
	ca.send(t, "b\r")
	waitForText(t, ca.out, "[ DIALUP-BBS ]", 3*time.Second)
	ca.send(t, "x\r")
	waitForText(t, ca.out, "NO CARRIER", 3*time.Second)
	if err := ca.sess.Wait(); err != nil {
		t.Fatalf("ca sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestSSHServer_MultiLanguageSwitchAndPersistence(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "bbs.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	if _, err := st.RegisterUser("polyglot", "pass1234", "다국어"); err != nil {
		t.Fatalf("RegisterUser: %v", err)
	}

	hostKey, err := sshserver.LoadOrCreateHostKey(filepath.Join(t.TempDir(), "host_key"))
	if err != nil {
		t.Fatalf("LoadOrCreateHostKey: %v", err)
	}

	hub := chat.NewHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hub.Run(ctx)

	app := bbs.NewApp(st, hub, moderation.NewRateLimiter(), bbs.Options{
		DefaultLang: "ko",
		IntroDelay:  0,
	})
	srv := sshserver.NewServer("127.0.0.1:0", hostKey, "i18n-test-secret", app.HandleSession)
	addr, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(ctx)
	}()

	// 1. Switch language on login screen before authenticating, then log in & switch via settings.
	c1 := dialTestClient(t, addr.String())
	defer c1.closeAll()

	waitForText(t, c1.out, "로그인 ID 또는 명령", 3*time.Second)
	c1.send(t, "lang en\r")
	waitForText(t, c1.out, "Login ID or command", 3*time.Second)

	c1.send(t, "polyglot\r")
	waitForText(t, c1.out, "Password >>", 3*time.Second)
	c1.send(t, "pass1234\r")
	// Existing member defaults to stored 'ko' on login until updated while authenticated.
	waitForText(t, c1.out, "1. 채널 목록", 3*time.Second)

	// Quick switch in plaza to English, then Settings (6 -> 5 -> ja).
	c1.send(t, "lang en\r")
	waitForText(t, c1.out, "1. Channel Directory", 3*time.Second)

	c1.send(t, "6\r")
	waitForText(t, c1.out, "5. Change Language", 3*time.Second)
	c1.send(t, "5\r")
	waitForText(t, c1.out, "Choose language", 3*time.Second)
	c1.send(t, "ja\r")
	waitForText(t, c1.out, "5. 言語変更", 3*time.Second)
	c1.send(t, "b\r")
	waitForText(t, c1.out, "1. チャンネル一覧", 3*time.Second)
	c1.send(t, "x\r")
	waitForText(t, c1.out, "NO CARRIER", 3*time.Second)
	if err := c1.sess.Wait(); err != nil {
		t.Fatalf("c1 sess.Wait: %v", err)
	}

	// 2. Reconnect on a new session and confirm member's persisted Japanese preference loads.
	c2 := dialTestClient(t, addr.String())
	defer c2.closeAll()

	waitForText(t, c2.out, "로그인 ID 또는 명령", 3*time.Second)
	c2.send(t, "polyglot\r")
	waitForText(t, c2.out, "비밀번호 >>", 3*time.Second)
	c2.send(t, "pass1234\r")
	waitForText(t, c2.out, "1. チャンネル一覧", 3*time.Second)
	c2.send(t, "x\r")
	waitForText(t, c2.out, "NO CARRIER", 3*time.Second)
	if err := c2.sess.Wait(); err != nil {
		t.Fatalf("c2 sess.Wait: %v", err)
	}

	cancel()
	if err := <-serveDone; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}
