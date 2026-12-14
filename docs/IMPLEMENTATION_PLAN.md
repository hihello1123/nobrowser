# dialup-bbs 구현 계획서

## 1. 프로젝트 개요 및 컨셉

- **프로젝트명 (가칭)**: `dialup-bbs` *(추후 원하는 이름으로 변경 가능)*
- **핵심 컨셉**:
  - **SSH 프로토콜 전용 순수 라인 CLI 커뮤니티 서버** (`ssh -p 2222 <host>`)
  - 90년대 PC통신(하이텔·천리안·나우누리)의 **동호회 이동(`go <채널ID>`) + 순수 텍스트 명령어** 감성에, **디시인사이드 마이너 갤러리 / 아카라이브**처럼 **누구나 직접 채널을 개설하고 주딱(방장)·파딱(부관리자)이 자율적으로 운영하는 구조**를 결합
  - **웹 포트(HTTP/HTTPS) 미개방**: 브라우저 접속 불가, 구글·네이버 등 검색엔진 노출 0%의 폐쇄형 비밀 아지트 느낌을 주면서 실제로는 SSH 클라이언트만 있으면 누구나 다운로드 없이 바로 접속 가능
  - **Self-Hosted 오픈소스**: GitHub에 공개해 누구나 단일 바이너리 또는 Docker로 자신만의 터미널 커뮤니티를 띄울 수 있도록 구성

---

## 2. 기술 스택 및 핵심 라이브러리

| 구분 | 선택 기술 | 선정 이유 |
| :--- | :--- | :--- |
| **언어** | Go (`1.27.4`) | Goroutine + Channel 기반 동시성 터미널 I/O에 최적화, 단일 바이너리 배포 |
| **SSH 서버** | `golang.org/x/crypto/ssh` | 외부 래퍼 최소화, 커넥션·채널·PTY·공개키 지문 직접 제어 |
| **비밀번호 해시** | `golang.org/x/crypto/bcrypt` | 계정 비밀번호 안전 해싱 |
| **터미널 폭 계산** | `github.com/mattn/go-runewidth` | 한글(2컬럼)·영문(1컬럼) 백스페이스/줄바꿈 깨짐 방지 |
| **데이터베이스** | SQLite (`modernc.org/sqlite`) | Pure Go 드라이버라 Windows/Linux 모두 **GCC(CGO) 없이** 단일 바이너리 빌드 가능 |
| **배포 형태** | 단일 실행 파일 + 경량 `Dockerfile` | 별도 런타임 설치 없이 실행 가능 |

---

## 3. 계정·권한·차단 설계

### 3.1 접속 및 계정 모델 (`ID/PW + guest`)
- **일반 회원 (`ID / 비밀번호`)**:
  - 접속 화면에서 `join`으로 간단 가입 또는 기존 `ID` 입력 후 로그인 (`bcrypt` 해시 저장)
  - 집·회사 등 다른 PC에서 접속해도 **채널 주딱/파딱 권한이 그대로 유지**됨 *(추후 SSH 공개키 자동 로그인 연동 확장 가능)*
- **비회원 (`guest`)**:
  - 로그인 화면에서 `guest` 입력 시 별도 가입 없이 즉시 입장 (유동닉 `익명(xxxx)` 부여, 여기서 `xxxx`는 IP 해시 앞 4자리)
  - 채널 구경, 글/댓글 작성, 대화방 참여 가능
  - **제한**: 채널 개설, 주딱/파딱 관리 권한은 로그인 회원만 사용 가능

### 3.2 채널 & 주딱/파딱 권한 모델
- **채널 단위 구성**: 각 채널은 **게시판(공지 + 일반 글/댓글) + 채널 전용 실시간 대화방** 1세트로 구성
- **주딱 (`owner`, 채널 개설자)**:
  - 채널 소개문/공지 지정 및 해제
  - 채널 내 모든 게시글·댓글 삭제
  - 채널 단위 유저 차단/해제 (`channel_bans`)
  - 부관리자(**파딱**, `manager`) 임명/해제
- **파딱 (`manager`, 부관리자)**:
  - 채널 내 게시글·댓글 삭제
  - 채널 단위 유저 차단/해제

### 3.3 차단 2단계 분리
1. **채널 차단 (`channel_bans`)**: 주딱·파딱이 내 채널에서만 특정 회원 또는 `guest` IP 해시를 출입·작성 차단 (다른 채널 이용은 가능)
2. **전체 차단 (`global_bans`)**: 서로 다른 N명(`BBS_REPORT_THRESHOLD`)에게 누적 신고 시 서버 전체 기간제 자동 차단 (`BBS_BAN_HOURS`)
   - 원본 IP는 절대 저장하지 않고, 서버 메모리에서 `HMAC-SHA256(secret, ip)` 해시 변환 후 즉시 폐기

---

## 4. 선행 조건 및 환경변수 (`.env.example`)

```env
# SSH 리슨 주소
BBS_ADDR=:2222

# SSH 호스트 개인키 경로 (최초 실행 시 자동 생성, Git 제외)
BBS_HOST_KEY_PATH=./data/ssh_host_key

# SQLite DB 파일 경로 (Git 제외)
BBS_DB_PATH=./data/bbs.db

# IP 해시용 HMAC-SHA256 비밀키 (운영 시 반드시 무작위 문자열로 변경)
BBS_IP_HASH_SECRET=change-this-to-a-random-secret-key

# 최근 24시간 내 서로 다른 신고자 N명 이상 누적 시 전체 자동 차단
BBS_REPORT_THRESHOLD=3

# 전체 자동 차단 유지 시간 (시간 단위)
BBS_BAN_HOURS=24
```

- **보안 유의**: `.env`, `./data/ssh_host_key`, `./data/*.db`는 `.gitignore`에 포함합니다.

---

## 5. 디렉토리 구조

```text
dialup-bbs/
├── cmd/
│   └── bbs-server/
│       └── main.go              # 서버 엔트리포인트, 의존성 조립, Graceful Shutdown
├── internal/
│   ├── config/
│   │   └── config.go            # 환경변수 및 .env 로드·검증
│   ├── sshserver/
│   │   ├── hostkey.go           # SSH 호스트 키 로드 및 최초 자동 생성
│   │   └── server.go            # SSH 리스너, PTY 처리, 활성 세션 레지스트리, 세션 Goroutine
│   ├── terminal/
│   │   ├── line_reader.go       # 한글 2컬럼 폭 대응 순수 라인 CLI 입력기 (비밀번호 마스킹 포함)
│   │   ├── theme.go             # ANSI 컬러 테마 (하이텔 블루 / 그린 터미널 / 모노)
│   │   └── modem.go             # 접속(ATDT 01410... CONNECT 56000) 및 종료(NO CARRIER) 연출
│   ├── bbs/
│   │   ├── memory_store.go      # Phase 1 인메모리 저장소 (Phase 2에서 SQLite Store로 교체)
│   │   ├── session.go           # 로그인(ID/PW/guest/join), 메인 광장, 설정, 채널 점프
│   │   └── board.go             # (Phase 2~3) 채널 게시판/글/댓글, 주딱/파딱 관리 명령어
│   ├── chat/
│   │   └── hub.go               # (Phase 3) Goroutine + Channel + select 기반 채널별 대화방 Hub
│   ├── store/
│   │   ├── sqlite.go            # (Phase 2) SQLite 연결 및 스키마 자동 마이그레이션/시드
│   │   └── repository.go        # (Phase 2) Users/Channels/Posts/Comments/Bans/Reports CRUD
│   └── moderation/
│       ├── identity.go          # HMAC-SHA256 IP 해시 및 짧은 유동닉 ID(ShortID)
│       ├── ban.go               # (Phase 4) 중복 신고 방지 및 전체 기간제 자동 차단
│       └── ratelimit.go         # (Phase 4) 세션별 도배 방지
├── docs/
│   └── IMPLEMENTATION_PLAN.md   # 본 구현 계획서
├── .env.example
├── .gitignore
├── go.mod
├── Dockerfile                   # (Phase 4)
└── README.md                    # (Phase 4)
```

---

## 6. 데이터베이스 스키마 (SQLite, Phase 2 적용)

서버 기동 시 `CREATE TABLE IF NOT EXISTS`로 자동 생성하며, 기본 채널 3개(`notice` 공지사항, `free` 자유갤러리, `dev` 개발자갤러리)를 초기 시드합니다.

1. **`users`**
   - `id` (INTEGER, PK)
   - `username` (TEXT, UNIQUE): 로그인 ID (`a-z0-9_`)
   - `password_hash` (TEXT): `bcrypt` 해시
   - `nickname` (TEXT): 표시 닉네임
   - `theme` (TEXT): `blue` | `green` | `mono`
   - `created_at` (DATETIME), `last_seen_at` (DATETIME)

2. **`channels`**
   - `id` (INTEGER, PK)
   - `slug` (TEXT, UNIQUE): 채널 영문 ID (`go <slug>` 명령에 사용, 예: `dev`, `baseball`)
   - `name` (TEXT): 채널 이름 (예: `개발자갤러리`)
   - `description` (TEXT): 채널 소개
   - `owner_id` (INTEGER, FK → `users.id`): 주딱
   - `created_at` (DATETIME)

3. **`channel_managers`** (파딱 목록)
   - `channel_id` (INTEGER, FK → `channels.id`)
   - `user_id` (INTEGER, FK → `users.id`)
   - `granted_by` (INTEGER, FK → `users.id`)
   - `created_at` (DATETIME)
   - PK: `(channel_id, user_id)`

4. **`channel_bans`** (채널 단위 차단)
   - `id` (INTEGER, PK)
   - `channel_id` (INTEGER, FK → `channels.id`)
   - `target_user_id` (INTEGER, NULLABLE): 회원 차단 시
   - `target_ip_hash` (TEXT, NULLABLE): 비회원/IP 차단 시
   - `banned_by` (INTEGER, FK → `users.id`)
   - `reason` (TEXT)
   - `banned_until` (DATETIME)
   - `created_at` (DATETIME)

5. **`posts`**
   - `id` (INTEGER, PK)
   - `channel_id` (INTEGER, FK → `channels.id`)
   - `author_user_id` (INTEGER, NULLABLE)
   - `author_nick` (TEXT)
   - `author_ip_hash` (TEXT)
   - `title` (TEXT), `body` (TEXT)
   - `is_notice` (INTEGER, DEFAULT 0): 주딱/파딱 상단 고정 공지
   - `is_deleted` (INTEGER, DEFAULT 0)
   - `created_at` (DATETIME)

6. **`comments`**
   - `id` (INTEGER, PK)
   - `post_id` (INTEGER, FK → `posts.id`)
   - `author_user_id` (INTEGER, NULLABLE)
   - `author_nick` (TEXT)
   - `author_ip_hash` (TEXT)
   - `body` (TEXT)
   - `is_deleted` (INTEGER, DEFAULT 0)
   - `created_at` (DATETIME)

7. **`reports`**
   - `id` (INTEGER, PK)
   - `reporter_hash` (TEXT), `target_hash` (TEXT)
   - `target_type` (TEXT): `post` | `comment` | `chat`
   - `target_id` (INTEGER)
   - `reason` (TEXT)
   - `created_at` (DATETIME)
   - **제약**: `(reporter_hash, target_hash, target_type, target_id)` 유니크 인덱스로 동일인의 중복 신고 연타 차단

8. **`global_bans`**
   - `id` (INTEGER, PK)
   - `target_hash` (TEXT)
   - `reason` (TEXT)
   - `banned_until` (DATETIME)
   - `created_at` (DATETIME)

---

## 7. CLI 화면 흐름 및 명령어 명세

### 7.1 접속 및 로그인 흐름
1. `ssh -p 2222 <host>` 연결
2. 서버 메모리에서 `ip_hash` 계산 후 `global_bans` 만료 여부 조회 (차단 중이면 안내 후 즉시 종료)
3. **모뎀 다이얼업 인트로** 출력 (`ATZ` → `ATDT 01410...` → `CONNECT 56000 / V.90`)
4. **로그인 프롬프트**:
   - 기존 `ID` 입력 → 비밀번호 입력 후 로그인
   - `guest` 입력 → 비회원(`익명(xxxx)`)으로 즉시 입장
   - `join` 입력 → 새 `ID` / 비밀번호 / 닉네임 등록 후 자동 로그인
   - `x` 입력 → `NO CARRIER` 종료

### 7.2 메인 광장 메뉴

```text
==================================================
   [ DIALUP-BBS ]  터미널 전용 커뮤니티 v0.1
   접속자: 홍길동 (@hong)  |  접속중: 3명
==================================================
  1. 채널 목록            2. 채널 검색
  3. 새 채널 개설         4. 전체 실시간 광장
  5. 현재 접속자          6. 설정 (닉네임 / 테마)
--------------------------------------------------
  go <채널ID> (바로이동) | t(광장) | h(도움말) | x(종료)
선택 >>
```

- `go <채널ID>` (예: `go dev`): 어디서든 해당 채널 게시판으로 즉시 점프
- `x`: `NO CARRIER` 출력 후 연결 종료

### 7.3 채널 내부 명령어 (Phase 2~3)
- `글번호`: 게시글 본문 + 댓글 보기
- `w`: 새 글 작성 (제목 입력 → 본문 여러 줄 입력 → `.` 단독 입력으로 저장)
- `c`: (글 상세에서) 댓글 작성
- `chat`: 현재 채널의 **전용 실시간 대화방** 입장
- `r`: 게시글/댓글 신고 (전체 누적 신고 대상)
- `n` / `p`: 다음·이전 페이지
- `b` / `t`: 채널 목록 / 메인 광장으로 이동
- **주딱/파딱 전용 관리 명령어**:
  - `/manage`: 채널 관리 메뉴 (소개 변경, 파딱 임명/해제, 채널 차단 목록)
  - `/del <글번호>`: 해당 글(또는 댓글) 삭제
  - `/notice <글번호>`: 채널 상단 공지 고정/해제
  - `/ban <대상>`: 채널 단위 출입·작성 차단

### 7.4 실시간 대화방 명령어 (Phase 3)
- `/who`: 현재 대화방 접속자 목록
- `/rooms`: 활성 채널 대화방 목록 및 인원 수
- `/join <채널ID>`: 다른 채널 대화방으로 이동
- `/report <닉네임>`: 대화방 내 악성 유저 신고
- `/leave`: 대화방 퇴장 후 채널 게시판 복귀

---

## 8. 단계별 구현 로드맵 (Phase 1 ~ Phase 4)

### Phase 1: Go 모듈 초기화 + SSH 서버 + 모뎀 연출 + 계정/채널 뼈대
- **작업**:
  - `go.mod`, `.gitignore`, `.env.example`, `internal/config`, `internal/moderation/identity.go`
  - `internal/sshserver`: ED25519 호스트 키 자동 생성, PTY 처리, 활성 세션 레지스트리
  - `internal/terminal`: 모뎀 인트로/종료 연출, 3종 ANSI 테마, 한글 2컬럼 백스페이스 대응 `LineReader`
  - `internal/bbs`: `guest` / `join` / `ID+PW` 로그인(인메모리 `bcrypt`), 메인 광장, 채널 목록/검색/개설(주딱 배지)/`go <채널ID>` 프리뷰, 현재 접속자, 닉네임·테마 설정
- **완료 기준 & 로컬 검증**:
  - `go test -v ./...` 통과 (모듈 단위 테스트 + 실제 `ssh.Dial` 통합 테스트)
  - `go build -o bbs-server.exe ./cmd/bbs-server` 후 `ssh -p 2222 localhost` 접속, `join`/채널 개설/`go <채널ID>`/한글 백스페이스/`x` 종료 확인

### Phase 2: SQLite 영속 저장 + 채널 게시판/글쓰기/댓글
- **작업**:
  - `modernc.org/sqlite` 연동, `store/sqlite.go` 스키마 마이그레이션 및 기본 채널 시드
  - `bbs/memory_store.go`를 SQLite Repository로 교체
  - 채널 내부 글 목록(공지 상단 고정 + 페이징), 글 읽기, 멀티라인 글쓰기(`w`), 댓글(`c`) 구현
- **완료 기준 & 로컬 검증**:
  - 서버 재시작 후에도 가입 계정, 개설한 채널(주딱 권한), 게시글/댓글이 그대로 유지됨을 확인

### Phase 3: 주딱/파딱 관리 + Goroutine/Channel 기반 채널별 대화방 Hub
- **작업**:
  - 주딱/파딱 권한 검사 및 `/manage`, `/del`, `/notice`, `/ban` (`channel_bans`) 구현
  - `chat/hub.go` 구현 (`register`, `unregister`, `broadcast`, `switchRoom` 채널 + 단일 `select` 루프)
  - 전체 광장(`4`) 및 채널별 대화방(`chat`) 실시간 연동
- **완료 기준 & 로컬 검증**:
  - 주딱이 파딱 임명·글 삭제·채널 차단 후 차단된 세션의 작성 거절 확인
  - 다수 터미널 동시 접속 상태에서 채널별 대화방 송수신 및 비정상 종료 시 고루틴 누수/패닉 없음 확인

### Phase 4: 전체 누적 신고 차단 + 도배 방지 + 배포 패키징
- **작업**:
  - `moderation/ban.go`, `moderation/ratelimit.go` 구현 (`global_bans`, 중복 신고 방지, Rate Limit)
  - 게시판 `r` 및 대화방 `/report` 연동
  - 핵심 패키지 단위/통합 테스트 보강
  - 멀티스테이지 `Dockerfile`, GitHub 공개용 `README.md` 작성
- **완료 기준 & 로컬 검증**:
  - `go test -v ./...` 전체 통과
  - 서로 다른 세션 3개에서 동일 대상 신고 시 `global_bans` 등록 및 재접속 거절 확인
  - 단일 바이너리 및 Docker 빌드 확인

---

## 9. 주요 기술 포인트 및 주의사항

1. **Windows OpenSSH 한글 입력 폭 처리**
   - Windows 기본 `ssh.exe`에서 한글 입력 후 백스페이스를 누를 때, 서버가 1컬럼만 지우면 화면에 잔상이 남거나 앞 프롬프트까지 지워질 수 있습니다.
   - `github.com/mattn/go-runewidth`로 마지막 룬(rune)의 표시 폭(1 또는 2)을 계산해 `\b \b` 또는 `\b\b  \b\b`를 출력하는 전용 라인 리더를 사용합니다.

2. **원본 IP 미저장 원칙**
   - 접속 시 소켓의 원본 IP는 서버 메모리에서 `HMAC-SHA256(secret, ip)` 해시로 변환한 뒤 즉시 폐기하며, DB·로그 어디에도 평문 IP를 남기지 않습니다.

3. **Raw PTY 줄바꿈 규칙**
   - SSH PTY 터미널은 `\n`만 보내면 커서가 아래로만 내려가고 행 처음으로 돌아가지 않으므로, 서버 출력은 항상 `\r\n`을 사용합니다.
