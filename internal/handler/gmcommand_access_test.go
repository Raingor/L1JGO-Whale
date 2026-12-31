package handler

import (
	"bytes"
	"testing"

	"github.com/l1jgo/server/internal/config"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 非 GM（AccessLevel < 200）必須完全無法執行 "." GM 指令；GM（>= 200）仍可正常使用。
func TestGMCommandRejectedForNonGMPlayer(t *testing.T) {
	commands := []string{
		".lawful +1000",
		".lawful -500",
		".item 31 1 0",
		".level 99",
		".move 32596 32930",
		".gold 999999",
	}

	for _, access := range []int16{0, 1, 199} {
		for _, cmd := range commands {
			capture := &captureGMCommandManager{}
			sess, player, deps := newGMItemCommandTestContext(t, capture)
			player.AccessLevel = access

			if HandleGMCommand(sess, player, cmd, deps) {
				t.Fatalf("非 GM(access=%d) 的指令 %q 不應被消耗", access, cmd)
			}
			if capture.called || capture.lawfulCalled {
				t.Fatalf("非 GM(access=%d) 的指令 %q 不得觸發 GM 行為: item=%v lawful=%v", access, cmd, capture.called, capture.lawfulCalled)
			}
		}
	}

	// nil player 也不得執行。
	capture := &captureGMCommandManager{}
	sess, _, deps := newGMItemCommandTestContext(t, capture)
	if HandleGMCommand(sess, nil, ".lawful +1000", deps) {
		t.Fatal("player 為 nil 時不應消耗 GM 指令")
	}
	if capture.lawfulCalled {
		t.Fatal("player 為 nil 時不得觸發 GM 行為")
	}
}

func TestGMCommandAllowedAtAccessLevel200(t *testing.T) {
	capture := &captureGMCommandManager{}
	sess, player, deps := newGMItemCommandTestContext(t, capture)

	if !HandleGMCommand(sess, player, ".lawful +1000", deps) {
		t.Fatal("GM(access=200) 的 .lawful 應被消耗")
	}
	if !capture.lawfulCalled || capture.lawfulDelta != 1000 {
		t.Fatalf("GM(access=200) 應執行 .lawful: called=%v delta=%d", capture.lawfulCalled, capture.lawfulDelta)
	}
}

// 走完整 C_CHAT 路徑：非 GM 的 "." 文字只當一般聊天廣播，不觸發 GM；
// GM 的 "." 指令被消耗，且不會當成聊天內容廣播。
func TestHandleChatDotCommandPermissionIsolation(t *testing.T) {
	buildWorld := func(speaker *world.PlayerInfo, otherSess *l1net.Session) *world.State {
		ws := world.NewState()
		ws.AddPlayer(speaker)
		ws.AddPlayer(&world.PlayerInfo{
			SessionID: otherSess.ID,
			Session:   otherSess,
			CharID:    8002,
			Name:      "nearby",
			X:         101,
			Y:         100,
			MapID:     900,
		})
		return ws
	}

	t.Run("ordinary player", func(t *testing.T) {
		capture := &captureGMCommandManager{}
		speakerSess := newHandlerTestSession(t, 1)
		otherSess := newHandlerTestSession(t, 2)
		speaker := &world.PlayerInfo{
			SessionID: speakerSess.ID,
			Session:   speakerSess,
			CharID:    8001,
			Name:      "ordinary",
			X:         100,
			Y:         100,
			MapID:     900,
			Inv:       world.NewInventory(),
		}
		ws := buildWorld(speaker, otherSess)
		deps := &Deps{
			World:  ws,
			Items:  mustLoadGMItemCommandItems(t),
			GMCmd:  capture,
			Config: &config.Config{},
			Log:    zap.NewNop(),
		}

		HandleChat(speakerSess, chatShowIDReader(ChatNormal, ".lawful +1000"), deps)

		if capture.lawfulCalled || capture.lawfulDelta != 0 {
			t.Fatalf("一般玩家的 .lawful 不得執行: called=%v delta=%d", capture.lawfulCalled, capture.lawfulDelta)
		}
		pkts := drainHandlerTestPackets(otherSess)
		if !hasHandlerChatPacket(pkts, ChatNormal, speaker.CharID) {
			t.Fatal("一般玩家的 \".lawful +1000\" 應作為一般聊天廣播")
		}
		if !bytes.Contains(handlerPacketsJoined(pkts), []byte(".lawful +1000")) {
			t.Fatal("一般聊天應保留原始文字 \".lawful +1000\"")
		}
	})

	t.Run("GM player", func(t *testing.T) {
		capture := &captureGMCommandManager{}
		speakerSess := newHandlerTestSession(t, 1)
		otherSess := newHandlerTestSession(t, 2)
		speaker := &world.PlayerInfo{
			SessionID:   speakerSess.ID,
			Session:     speakerSess,
			CharID:      8003,
			Name:        "gm",
			X:           100,
			Y:           100,
			MapID:       900,
			AccessLevel: gmMinAccessLevel,
			Inv:         world.NewInventory(),
		}
		ws := buildWorld(speaker, otherSess)
		deps := &Deps{
			World:  ws,
			Items:  mustLoadGMItemCommandItems(t),
			GMCmd:  capture,
			Config: &config.Config{},
			Log:    zap.NewNop(),
		}

		HandleChat(speakerSess, chatShowIDReader(ChatNormal, ".lawful +1000"), deps)

		if !capture.lawfulCalled || capture.lawfulDelta != 1000 {
			t.Fatalf("GM 的 .lawful 應被執行: called=%v delta=%d", capture.lawfulCalled, capture.lawfulDelta)
		}
		if pkts := drainHandlerTestPackets(otherSess); hasHandlerChatPacket(pkts, ChatNormal, speaker.CharID) {
			t.Fatal("GM 指令不應作為一般聊天廣播給其他玩家")
		}
	})
}

func handlerPacketsJoined(pkts [][]byte) []byte {
	var out []byte
	for _, p := range pkts {
		out = append(out, p...)
	}
	return out
}
