#!/usr/bin/env bash
# 在這台 Mac 上更新 YT Recap：取得最新程式碼 → 單元測試 → 建置 universal 版
# → 取代「應用程式」裡的 YT Recap → 重新開啟。
# 設定、歷史紀錄、自訂版型與工具都在 ~/Library/Application Support/YouTubeStudy，不受影響。
#
#   scripts/update-mac.sh               完整更新
#   scripts/update-mac.sh --no-pull     不 git pull，用目前的程式碼
#   scripts/update-mac.sh --skip-tests  略過單元測試
#   scripts/update-mac.sh --dmg         另外在 build/bin 打包一份 dmg
#   scripts/update-mac.sh --build-only  只建置，不安裝
#   scripts/update-mac.sh -y            app 執行中時不詢問，直接關閉
set -euo pipefail

APP_NAME="YT Recap"
DEST="/Applications/$APP_NAME.app"
BUILT="build/bin/yt-recap.app"

PULL=1 TESTS=1 DMG=0 INSTALL=1 YES=0
for arg in "$@"; do
	case $arg in
	--no-pull) PULL=0 ;;
	--skip-tests) TESTS=0 ;;
	--dmg) DMG=1 ;;
	--build-only) INSTALL=0 ;;
	-y | --yes) YES=1 ;;
	-h | --help)
		sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*)
		echo "不認得的參數：$arg（用 --help 看說明）" >&2
		exit 2
		;;
	esac
done

cd "$(dirname "$0")/.."
step() { printf '\n\033[1;34m▶ %s\033[0m\n' "$*"; }
running() { pgrep -f "$DEST/Contents/MacOS/" >/dev/null; }

for cmd in go wails git; do
	command -v "$cmd" >/dev/null || {
		echo "找不到 $cmd，請先安裝" >&2
		exit 1
	}
done

if [[ $PULL == 1 ]]; then
	step "取得最新程式碼（$(git branch --show-current)）"
	if [[ -n $(git status --porcelain --untracked-files=no) ]]; then
		echo "有尚未 commit 的改動，略過 git pull，直接用目前的程式碼建置"
	else
		git pull --ff-only
	fi
fi

if [[ $TESTS == 1 ]]; then
	step "單元測試"
	go test ./internal/...
fi

step "建置 universal 版（Intel + Apple Silicon）"
wails build -platform darwin/universal | grep -E "Built|ERROR|rror" || true
[[ -d $BUILT ]] || {
	echo "建置失敗：找不到 $BUILT" >&2
	exit 1
}
version=$(/usr/libexec/PlistBuddy -c "Print :CFBundleShortVersionString" "$BUILT/Contents/Info.plist")
commit=$(git rev-parse --short HEAD)
dirty=""
[[ -z $(git status --porcelain --untracked-files=no) ]] || dirty="（含未 commit 的改動）"
echo "版本 $version，commit $commit$dirty"

if [[ $DMG == 1 ]]; then
	step "打包 dmg"
	stage=$(mktemp -d)
	trap 'rm -rf "$stage"' EXIT
	ditto "$BUILT" "$stage/$APP_NAME.app"
	ln -s /Applications "$stage/Applications"
	dmg="build/bin/YT-Recap-macOS-$(date +%F)-$commit.dmg"
	hdiutil create -volname "$APP_NAME" -srcfolder "$stage" -fs HFS+ -format UDZO -ov "$dmg" >/dev/null
	hdiutil verify "$dmg" >/dev/null 2>&1
	echo "已產生 $dmg"
fi

if [[ $INSTALL == 0 ]]; then
	echo
	echo "只建置，未安裝。新版在 $BUILT"
	exit 0
fi

step "安裝到 $DEST"
if running; then
	if [[ $YES == 0 ]]; then
		read -r -p "YT Recap 正在執行，要關閉它並更新嗎？處理中的工作會中斷。[y/N] " answer
		[[ $answer == [yY]* ]] || {
			echo "已取消安裝。新版在 $BUILT"
			exit 0
		}
	fi
	osascript -e "quit app \"$APP_NAME\"" >/dev/null 2>&1 || true
	for _ in {1..20}; do
		running || break
		sleep 0.5
	done
	if running; then
		echo "YT Recap 沒有關閉，請手動結束後再執行一次" >&2
		exit 1
	fi
fi

# 先複製到旁邊再換掉，複製失敗時舊版還在。
rm -rf "$DEST.new"
ditto "$BUILT" "$DEST.new"
rm -rf "$DEST"
mv "$DEST.new" "$DEST"
echo "已更新為版本 $version（$commit）"
open "$DEST"
