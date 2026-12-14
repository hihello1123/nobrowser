package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"dialup-bbs/internal/terminal"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
	})
	return st
}

func TestStore_UsersAndChannels(t *testing.T) {
	st := openTestStore(t)

	alice, err := st.RegisterUser("alice", "pass1234", "앨리스")
	if err != nil {
		t.Fatalf("RegisterUser alice: %v", err)
	}
	bob, err := st.RegisterUser("bob", "pass1234", "밥")
	if err != nil {
		t.Fatalf("RegisterUser bob: %v", err)
	}

	if _, err := st.RegisterUser("alice", "otherpass", "중복"); !errors.Is(err, ErrUserExists) {
		t.Fatalf("expected ErrUserExists, got %v", err)
	}

	authed, err := st.AuthenticateUser("alice", "pass1234")
	if err != nil || authed.ID != alice.ID {
		t.Fatalf("AuthenticateUser failed: %+v, err=%v", authed, err)
	}
	if _, err := st.AuthenticateUser("alice", "wrong"); !errors.Is(err, ErrInvalidAuth) {
		t.Fatalf("expected ErrInvalidAuth, got %v", err)
	}

	if err := st.UpdateNickname(alice.ID, "뉴앨리스"); err != nil {
		t.Fatalf("UpdateNickname: %v", err)
	}
	if err := st.UpdateTheme(alice.ID, terminal.ThemeGreen); err != nil {
		t.Fatalf("UpdateTheme: %v", err)
	}
	if err := st.UpdateOutputMode(alice.ID, terminal.OutputDialup); err != nil {
		t.Fatalf("UpdateOutputMode: %v", err)
	}
	if err := st.UpdateLang(alice.ID, "en"); err != nil {
		t.Fatalf("UpdateLang: %v", err)
	}
	reloaded, err := st.GetUserByUsername("alice")
	if err != nil || reloaded.Nickname != "뉴앨리스" || reloaded.Theme != terminal.ThemeGreen || reloaded.OutputMode != terminal.OutputDialup || reloaded.Lang != "en" {
		t.Fatalf("reloaded user mismatch: %+v, err=%v", reloaded, err)
	}

	ch, err := st.CreateChannel("baseball", "야구갤러리", "국내야구 잡담", alice.ID)
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if role, err := st.GetChannelRole(ch.ID, alice.ID); err != nil || role != "owner" {
		t.Fatalf("expected owner role, got %q (err=%v)", role, err)
	}

	if err := st.AddChannelManager(ch.ID, "bob", alice.ID); err != nil {
		t.Fatalf("AddChannelManager: %v", err)
	}
	if role, err := st.GetChannelRole(ch.ID, bob.ID); err != nil || role != "manager" {
		t.Fatalf("expected manager role, got %q (err=%v)", role, err)
	}

	if err := st.AddChannelBan(ch.ID, &bob.ID, "iphash-bob", alice.ID, "도배", 24); err != nil {
		t.Fatalf("AddChannelBan: %v", err)
	}
	banned, banInfo, err := st.IsChannelBanned(ch.ID, &bob.ID, "")
	if err != nil || !banned || banInfo == nil {
		t.Fatalf("expected bob to be channel banned: banned=%v err=%v", banned, err)
	}
	bannedByIP, _, err := st.IsChannelBanned(ch.ID, nil, "iphash-bob")
	if err != nil || !bannedByIP {
		t.Fatalf("expected iphash-bob to be channel banned: %v %v", bannedByIP, err)
	}
	if err := st.RemoveChannelBan(ch.ID, banInfo.ID); err != nil {
		t.Fatalf("RemoveChannelBan: %v", err)
	}
	bannedAfter, _, _ := st.IsChannelBanned(ch.ID, &bob.ID, "iphash-bob")
	if bannedAfter {
		t.Fatal("expected channel ban to be lifted")
	}
}

func TestStore_PostsCommentsAndGlobalBan(t *testing.T) {
	st := openTestStore(t)

	alice, err := st.RegisterUser("alice", "pass1234", "앨리스")
	if err != nil {
		t.Fatalf("RegisterUser: %v", err)
	}
	ch, err := st.GetChannelBySlug("dev")
	if err != nil {
		t.Fatalf("GetChannelBySlug: %v", err)
	}

	p1, err := st.CreatePost(ch.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "첫 번째 글", "본문1")
	if err != nil {
		t.Fatalf("CreatePost p1: %v", err)
	}
	p2, err := st.CreatePost(ch.ID, nil, "익명(1234)", "hash-guest", "두 번째 글", "본문2")
	if err != nil {
		t.Fatalf("CreatePost p2: %v", err)
	}

	if pinned, err := st.TogglePostNotice(ch.ID, p1.ID); err != nil || !pinned {
		t.Fatalf("TogglePostNotice: pinned=%v err=%v", pinned, err)
	}

	list, total, err := st.ListPosts(ch.ID, 1, 10)
	if err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("ListPosts: len=%d total=%d err=%v", len(list), total, err)
	}
	// Pinned notice (p1) must appear before newer regular post (p2).
	if list[0].ID != p1.ID || list[1].ID != p2.ID {
		t.Fatalf("expected notice p1 first, got order %d, %d", list[0].ID, list[1].ID)
	}

	c1, err := st.CreateComment(p2.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "좋은 글이네요")
	if err != nil {
		t.Fatalf("CreateComment: %v", err)
	}
	if err := st.UpdatePost(ch.ID, p1.ID, "수정된 제목", "수정된 본문"); err != nil {
		t.Fatalf("UpdatePost: %v", err)
	}
	editedPost, err := st.GetPost(ch.ID, p1.ID)
	if err != nil || editedPost.Title != "수정된 제목" || editedPost.Body != "수정된 본문" || editedPost.UpdatedAt.IsZero() {
		t.Fatalf("UpdatePost mismatch: %+v err=%v", editedPost, err)
	}

	if err := st.UpdateComment(p2.ID, c1.ID, "수정된 댓글"); err != nil {
		t.Fatalf("UpdateComment: %v", err)
	}
	editedCmt, err := st.GetComment(p2.ID, c1.ID)
	if err != nil || editedCmt.Body != "수정된 댓글" || editedCmt.UpdatedAt.IsZero() {
		t.Fatalf("GetComment/UpdateComment mismatch: %+v err=%v", editedCmt, err)
	}

	comments, err := st.ListComments(p2.ID)
	if err != nil || len(comments) != 1 || comments[0].ID != c1.ID || comments[0].Body != "수정된 댓글" {
		t.Fatalf("ListComments: %+v err=%v", comments, err)
	}

	if err := st.SoftDeleteComment(p2.ID, c1.ID); err != nil {
		t.Fatalf("SoftDeleteComment: %v", err)
	}
	commentsAfter, _ := st.ListComments(p2.ID)
	if len(commentsAfter) != 0 {
		t.Fatalf("expected 0 comments after soft delete, got %d", len(commentsAfter))
	}

	// Duplicate report by same reporter must fail.
	if _, _, err := st.CreateReportAndMaybeBan("rep1", "hash-bad", "post", p2.ID, "스팸", 3, 24); err != nil {
		t.Fatalf("report 1: %v", err)
	}
	if _, _, err := st.CreateReportAndMaybeBan("rep1", "hash-bad", "post", p2.ID, "스팸", 3, 24); !errors.Is(err, ErrAlreadyReported) {
		t.Fatalf("expected ErrAlreadyReported, got %v", err)
	}

	cnt2, banned2, err := st.CreateReportAndMaybeBan("rep2", "hash-bad", "post", p2.ID, "도배", 3, 24)
	if err != nil || cnt2 != 2 || banned2 {
		t.Fatalf("report 2 unexpected: cnt=%d banned=%v err=%v", cnt2, banned2, err)
	}

	cnt3, banned3, err := st.CreateReportAndMaybeBan("rep3", "hash-bad", "post", p2.ID, "욕설", 3, 24)
	if err != nil || cnt3 != 3 || !banned3 {
		t.Fatalf("report 3 expected auto-ban: cnt=%d banned=%v err=%v", cnt3, banned3, err)
	}

	gb, err := st.GetActiveGlobalBan("hash-bad")
	if err != nil || gb == nil {
		t.Fatalf("expected active global ban, got gb=%v err=%v", gb, err)
	}

	// Verify GetChannelByID and cross-channel feed queries (ListHotPosts / ListRecentPosts).
	byID, err := st.GetChannelByID(ch.ID)
	if err != nil || byID.Slug != ch.Slug || byID.Name != ch.Name {
		t.Fatalf("GetChannelByID mismatch: %+v err=%v", byID, err)
	}
	if _, err := st.GetChannelByID(99999); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("expected ErrChannelNotFound, got %v", err)
	}

	p3, err := st.CreatePost(ch.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "인기 테스트 글", "댓글이 두 개 달릴 글")
	if err != nil {
		t.Fatalf("CreatePost p3: %v", err)
	}
	if _, err := st.CreateComment(p3.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "댓글1"); err != nil {
		t.Fatalf("CreateComment p3-1: %v", err)
	}
	if _, err := st.CreateComment(p3.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "댓글2"); err != nil {
		t.Fatalf("CreateComment p3-2: %v", err)
	}
	if _, err := st.CreateComment(p2.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "댓글 하나"); err != nil {
		t.Fatalf("CreateComment p2-2: %v", err)
	}
	p4, err := st.CreatePost(ch.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "블라인드 제외 글", "숨김 처리됨")
	if err != nil {
		t.Fatalf("CreatePost p4: %v", err)
	}
	if _, err := st.CreateComment(p4.ID, &alice.ID, "앨리스(@alice)", "hash-alice", "댓글셋"); err != nil {
		t.Fatalf("CreateComment p4-1: %v", err)
	}
	if err := st.BlindPost(p4.ID, "규정 위반", 24); err != nil {
		t.Fatalf("BlindPost p4: %v", err)
	}

	hot, err := st.ListHotPosts(5)
	if err != nil {
		t.Fatalf("ListHotPosts: %v", err)
	}
	if len(hot) != 2 || hot[0].ID != p3.ID || hot[1].ID != p2.ID {
		t.Fatalf("expected hot order [p3=%d, p2=%d], got %+v", p3.ID, p2.ID, hot)
	}
	if hot[0].ChannelSlug != ch.Slug || hot[0].CommentCount != 2 {
		t.Fatalf("unexpected hot metadata: %+v", hot[0])
	}

	recent, err := st.ListRecentPosts(5)
	if err != nil {
		t.Fatalf("ListRecentPosts: %v", err)
	}
	// p4 is blinded so recent order should be p3, p2, p1, followed by seeded welcome post #1.
	if len(recent) != 4 || recent[0].ID != p3.ID || recent[1].ID != p2.ID || recent[2].ID != p1.ID || recent[3].ID != 1 {
		t.Fatalf("expected recent order [p3=%d, p2=%d, p1=%d, 1], got %+v", p3.ID, p2.ID, p1.ID, recent)
	}
}

func TestStore_BlindGlobalBanAdminAndAuditLogs(t *testing.T) {
	st := openTestStore(t)

	alice, err := st.RegisterUser("alice", "pass1234", "앨리스")
	if err != nil {
		t.Fatalf("RegisterUser: %v", err)
	}
	ch, err := st.GetChannelBySlug("free")
	if err != nil {
		t.Fatalf("GetChannelBySlug: %v", err)
	}

	p, err := st.CreatePost(ch.ID, &alice.ID, "앨리스(@alice)", "hash-a", "문제 글", "본문")
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}

	if err := st.BlindPost(p.ID, "명예훼손 신고", 30); err != nil {
		t.Fatalf("BlindPost: %v", err)
	}
	loaded, err := st.GetPostByID(p.ID)
	if err != nil || !loaded.IsActiveBlind(time.Now()) || loaded.BlindReason != "명예훼손 신고" {
		t.Fatalf("expected blinded post, got %+v err=%v", loaded, err)
	}

	if err := st.UnblindPost(p.ID); err != nil {
		t.Fatalf("UnblindPost: %v", err)
	}
	loaded, _ = st.GetPostByID(p.ID)
	if loaded.IsActiveBlind(time.Now()) {
		t.Fatal("expected post to be unblinded")
	}

	// Global ban admin CRUD
	if err := st.AddGlobalBan("hash-x", "수동 차단", 12); err != nil {
		t.Fatalf("AddGlobalBan: %v", err)
	}
	bans, err := st.ListActiveGlobalBans()
	if err != nil || len(bans) != 1 {
		t.Fatalf("ListActiveGlobalBans: len=%d err=%v", len(bans), err)
	}
	if err := st.RemoveGlobalBan(bans[0].ID); err != nil {
		t.Fatalf("RemoveGlobalBan: %v", err)
	}
	bansAfter, _ := st.ListActiveGlobalBans()
	if len(bansAfter) != 0 {
		t.Fatalf("expected 0 bans after removal, got %d", len(bansAfter))
	}

	// Audit logs + purge
	if err := st.InsertAuditLog("post_create", &alice.ID, "앨리스(@alice)", "post", p.ID, "cipher-ip-1", "51234"); err != nil {
		t.Fatalf("InsertAuditLog: %v", err)
	}
	logs, err := st.ListAuditLogs("post_create", p.ID, 10)
	if err != nil || len(logs) != 1 || logs[0].EncryptedIP != "cipher-ip-1" {
		t.Fatalf("ListAuditLogs: %+v err=%v", logs, err)
	}
	cnt, oldest, err := st.AuditLogStats()
	if err != nil || cnt != 1 || oldest.IsZero() {
		t.Fatalf("AuditLogStats: cnt=%d oldest=%v err=%v", cnt, oldest, err)
	}
	purged, err := st.PurgeAuditLogsBefore(time.Now().Add(time.Hour))
	if err != nil || purged != 1 {
		t.Fatalf("PurgeAuditLogsBefore: purged=%d err=%v", purged, err)
	}
}

func TestStore_DevicesAndLinkCodes(t *testing.T) {
	st := openTestStore(t)

	alice, err := st.RegisterUser("alice", "pass1234", "앨리스")
	if err != nil {
		t.Fatalf("RegisterUser alice: %v", err)
	}
	bob, err := st.RegisterUser("bob", "pass1234", "밥")
	if err != nil {
		t.Fatalf("RegisterUser bob: %v", err)
	}

	d1, err := st.BindDevice(alice.ID, "SHA256:key-pc1", "집 PC")
	if err != nil || d1.Label != "집 PC" {
		t.Fatalf("BindDevice d1: %+v err=%v", d1, err)
	}

	// Same SSH key cannot be bound to another account (1 PC = 1 Account).
	if _, err := st.BindDevice(bob.ID, "SHA256:key-pc1", "도용 PC"); !errors.Is(err, ErrDeviceAlreadyBound) {
		t.Fatalf("expected ErrDeviceAlreadyBound, got %v", err)
	}

	// Lookup by fingerprint resolves alice.
	u, foundDev, err := st.GetUserByPubKeyFP("SHA256:key-pc1")
	if err != nil || u.Username != "alice" || foundDev.ID != d1.ID {
		t.Fatalf("GetUserByPubKeyFP: u=%+v d=%+v err=%v", u, foundDev, err)
	}

	// 1:N linking via 1-time code.
	code, _, err := st.CreateDeviceLinkCode(alice.ID, 5*time.Minute)
	if err != nil || len(code) != 9 {
		t.Fatalf("CreateDeviceLinkCode: code=%q err=%v", code, err)
	}
	u2, d2, err := st.ConsumeDeviceLinkCode(code, "SHA256:key-pc2", "회사 노트북")
	if err != nil || u2.ID != alice.ID || d2.Label != "회사 노트북" {
		t.Fatalf("ConsumeDeviceLinkCode: u=%+v d=%+v err=%v", u2, d2, err)
	}

	// Reusing 1-time code must fail.
	if _, _, err := st.ConsumeDeviceLinkCode(code, "SHA256:key-pc3", "재사용"); !errors.Is(err, ErrInvalidLinkCode) {
		t.Fatalf("expected ErrInvalidLinkCode on replay, got %v", err)
	}

	devices, err := st.ListUserDevices(alice.ID)
	if err != nil || len(devices) != 2 {
		t.Fatalf("ListUserDevices: len=%d err=%v", len(devices), err)
	}

	if err := st.UnbindDevice(alice.ID, d2.ID); err != nil {
		t.Fatalf("UnbindDevice: %v", err)
	}
	if _, _, err := st.GetUserByPubKeyFP("SHA256:key-pc2"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("expected ErrDeviceNotFound after unbind, got %v", err)
	}
}

func TestStore_SanitizesEscapesAndRejectsEmptyControlOnly(t *testing.T) {
	st := openTestStore(t)
	ch, err := st.GetChannelBySlug("dev")
	if err != nil {
		t.Fatalf("GetChannelBySlug dev: %v", err)
	}

	p, err := st.CreatePost(ch.ID, nil, "\x1b[31m익명\x1b[0m", "hash-1", "\x1b]0;evil\x07제목테스트", "첫줄\x1b[2J\r\n둘째줄\u009b")
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if p.Title != "제목테스트" || p.Body != "첫줄\n둘째줄" || p.AuthorNick != "익명" {
		t.Fatalf("unexpected sanitized post: %+v", p)
	}

	if _, err := st.CreateComment(p.ID, nil, "익명", "hash-1", "\x1b[2J\x1b]0;title\x07"); !errors.Is(err, ErrInvalidField) {
		t.Fatalf("expected ErrInvalidField for escape-only comment, got %v", err)
	}
}

func TestStore_LikesSearchMyActivityAndDirectMessages(t *testing.T) {
	st := openTestStore(t)

	alice, err := st.RegisterUser("alice", "pass1234", "앨리스")
	if err != nil {
		t.Fatalf("RegisterUser alice: %v", err)
	}
	bob, err := st.RegisterUser("bob", "pass1234", "밥")
	if err != nil {
		t.Fatalf("RegisterUser bob: %v", err)
	}
	ch, err := st.GetChannelBySlug("dev")
	if err != nil {
		t.Fatalf("GetChannelBySlug dev: %v", err)
	}

	p1, err := st.CreatePost(ch.ID, &alice.ID, "앨리스(@alice)", "h-a", "Go 터미널 팁", "SSH 프로토콜 정리")
	if err != nil {
		t.Fatalf("CreatePost p1: %v", err)
	}
	p2, err := st.CreatePost(ch.ID, &bob.ID, "밥(@bob)", "h-b", "일상 잡담", "커피 마시는 중")
	if err != nil {
		t.Fatalf("CreatePost p2: %v", err)
	}
	if _, err := st.CreateComment(p2.ID, &alice.ID, "앨리스(@alice)", "h-a", "저도 커피 한잔"); err != nil {
		t.Fatalf("CreateComment: %v", err)
	}

	// Likes toggle & hot-post ranking boost.
	liked, cnt, err := st.TogglePostLike(p1.ID, "u:2")
	if err != nil || !liked || cnt != 1 {
		t.Fatalf("TogglePostLike like: liked=%v cnt=%d err=%v", liked, cnt, err)
	}
	liked2, cnt2, err := st.TogglePostLike(p1.ID, "u:2")
	if err != nil || liked2 || cnt2 != 0 {
		t.Fatalf("TogglePostLike unlike: liked=%v cnt=%d err=%v", liked2, cnt2, err)
	}
	_, _, _ = st.TogglePostLike(p1.ID, "u:2")
	hot, err := st.ListHotPosts(5)
	if err != nil || len(hot) < 1 || hot[0].ID != p1.ID || hot[0].LikeCount != 1 {
		t.Fatalf("expected p1 first in hot posts (score=2), got %+v err=%v", hot, err)
	}

	// SearchPosts (global and channel-scoped).
	found, err := st.SearchPosts(0, "프로토콜", 10)
	if err != nil || len(found) != 1 || found[0].ID != p1.ID {
		t.Fatalf("SearchPosts global mismatch: %+v err=%v", found, err)
	}
	if none, err := st.SearchPosts(1, "프로토콜", 10); err != nil || len(none) != 0 {
		t.Fatalf("SearchPosts other channel expected 0, got %d err=%v", len(none), err)
	}

	// My activity (posts + comments).
	myPosts, err := st.ListPostsByUser(alice.ID, 10)
	if err != nil || len(myPosts) != 1 || myPosts[0].ID != p1.ID {
		t.Fatalf("ListPostsByUser mismatch: %+v err=%v", myPosts, err)
	}
	myCmts, err := st.ListCommentsByUser(alice.ID, 10)
	if err != nil || len(myCmts) != 1 || myCmts[0].PostID != p2.ID {
		t.Fatalf("ListCommentsByUser mismatch: %+v err=%v", myCmts, err)
	}

	// Direct messages: send, unread count, read, delete.
	dm, err := st.SendDirectMessage(bob.ID, "@alice", "  안녕\x1b[31m앨리스  ")
	if err != nil || dm.Body != "안녕앨리스" {
		t.Fatalf("SendDirectMessage: %+v err=%v", dm, err)
	}
	if unread, err := st.CountUnreadMessages(alice.ID); err != nil || unread != 1 {
		t.Fatalf("expected unread=1, got %d err=%v", unread, err)
	}
	inbox, err := st.ListInboxMessages(alice.ID, 10)
	if err != nil || len(inbox) != 1 || inbox[0].ID != dm.ID {
		t.Fatalf("ListInboxMessages mismatch: %+v err=%v", inbox, err)
	}
	sent, err := st.ListSentMessages(bob.ID, 10)
	if err != nil || len(sent) != 1 || sent[0].ID != dm.ID {
		t.Fatalf("ListSentMessages mismatch: %+v err=%v", sent, err)
	}
	readDM, err := st.ReadDirectMessage(alice.ID, dm.ID)
	if err != nil || !readDM.IsRead || readDM.Body != "안녕앨리스" {
		t.Fatalf("ReadDirectMessage mismatch: %+v err=%v", readDM, err)
	}
	if unreadAfter, _ := st.CountUnreadMessages(alice.ID); unreadAfter != 0 {
		t.Fatalf("expected unread=0 after reading, got %d", unreadAfter)
	}
	if err := st.DeleteDirectMessage(alice.ID, dm.ID); err != nil {
		t.Fatalf("DeleteDirectMessage: %v", err)
	}
	if _, err := st.ReadDirectMessage(alice.ID, dm.ID); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("expected ErrMessageNotFound after delete, got %v", err)
	}
}

func TestStore_BlockedTermsReportsAndDashboardStats(t *testing.T) {
	st := openTestStore(t)

	bt, err := st.AddBlockedTerm("도박사이트", "불법 광고")
	if err != nil || bt.Term != "도박사이트" {
		t.Fatalf("AddBlockedTerm: %+v err=%v", bt, err)
	}
	if _, err := st.AddBlockedTerm("도박사이트", "중복"); !errors.Is(err, ErrTermExists) {
		t.Fatalf("expected ErrTermExists, got %v", err)
	}
	terms, err := st.ListBlockedTerms()
	if err != nil || len(terms) != 1 || terms[0].ID != bt.ID {
		t.Fatalf("ListBlockedTerms: %+v err=%v", terms, err)
	}

	if _, _, err := st.CreateReportAndMaybeBan("rep-a", "tgt-a", "post", 1, "스팸 링크", 3, 24); err != nil {
		t.Fatalf("CreateReportAndMaybeBan: %v", err)
	}
	reports, err := st.ListRecentReports(10)
	if err != nil || len(reports) != 1 || reports[0].Reason != "스팸 링크" {
		t.Fatalf("ListRecentReports: %+v err=%v", reports, err)
	}

	stats, err := st.GetDashboardStats()
	if err != nil || stats.BlockedTerms != 1 || stats.Reports24h != 1 || stats.Channels < 3 {
		t.Fatalf("GetDashboardStats mismatch: %+v err=%v", stats, err)
	}

	if err := st.RemoveBlockedTerm(bt.ID); err != nil {
		t.Fatalf("RemoveBlockedTerm: %v", err)
	}
	if err := st.RemoveBlockedTerm(bt.ID); !errors.Is(err, ErrTermNotFound) {
		t.Fatalf("expected ErrTermNotFound, got %v", err)
	}
}
