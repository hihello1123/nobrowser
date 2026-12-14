# dialup-bbs Mobile (Flutter SSH Client)

HTTP/웹 포트를 열지 않는 **SSH 전용 모바일 터미널 앱**입니다.

## 주요 기능
- **앱 실행 즉시 지정 서버 자동 연결**: 별도 서버 주소 입력 화면 없이 빌드 시 고정된 `BBS_HOST:BBS_PORT`로 바로 SSH 접속
- **SSH 내장 터미널**: `dartssh2` + `xterm` 기반 표준 SSH PTY 접속 및 화면 리사이즈(`window-change`) 자동 반영
- **Ed25519 키 자동 생성·보관**: 첫 실행 시 기기 전용 `Ed25519` 키를 생성해 Secure Storage에 저장 → 서버의 `1기기 1계정 자동 로그인`과 바로 연동
- **TOFU 호스트 키 검증**: 최초 접속 시 서버 호스트 키를 신뢰 저장하고 변경 시 차단 (`⚙` 설정에서 `호스트 키 초기화` 제공)
- **모바일 퀵 버튼 바**: 키보드 위에서 `↵`, `t`, `b`, `#`, `go `, `1~6`, `w`, `chat`, `n`, `p`, `h`, `^C`, `x` 원터치 입력
- **CRT 테마 & 글자 크기 조절**: `그린 CRT` / `앰버 CRT` / `하이텔 블루` + `A-`/`A+`

## APK 빌드 방법 (GitHub Actions 사용)
1. GitHub 저장소의 **Settings → Secrets and variables → Actions → Variables**에 `BBS_HOST`(운영 서버 도메인/IP), `BBS_PORT`(예: `2222`)를 등록합니다.
2. 저장소를 푸시하면 **Actions → Mobile APK Build** 워크플로가 `dialup-bbs-mobile-apk` 아티팩트를 생성합니다.
3. 안드로이드 폰에 `app-release.apk`를 설치해 실행하면 즉시 커뮤니티 서버에 연결됩니다.

## 로컬에서 직접 빌드할 경우 (Flutter SDK 설치 후)
```bash
cd mobile
flutter create --project-name dialup_bbs_mobile --org com.dialupbbs --platforms=android .
rm -f test/widget_test.dart
flutter pub get
flutter analyze
flutter test
flutter build apk --release --dart-define=BBS_HOST=bbs.example.com --dart-define=BBS_PORT=2222
```
