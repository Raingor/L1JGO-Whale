package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

const (
	charCreateOK          byte = 0x02
	charCreateNameExists  byte = 0x06
	charCreateInvalidName byte = 0x09
	charCreateWrongAmount byte = 0x15
)

const (
	// 新角色起始地圖改為 Pipi 登入起始圖：說話之島（Whale 內部 map 0；Pipi zone_spawn 32580,32932，
	// 與 map_bindings.yaml b-0-pipi-terrain-0007 的 spawn 及 Whale map/0.txt 可通行格一致）。
	startX     int32 = 32580
	startY     int32 = 32932
	startMapID int16 = 0
)

// classicCreateStatCap mirrors the Classic character-creation single-stat cap (20).
const classicCreateStatCap int16 = 20

// validCreateStats validates the first-release classic four-class creation payload.
// Only classes 0..3 (royal/knight/elf/mage) may be created; old characters of other
// classes stay readable/playable. Each stat must be >= base and <= min(base+bonus, 20),
// and the total must be 75 (same total as Classic).
func validCreateStats(classType, str, dex, con, wis, cha, intel, baseStr, baseDex, baseCon, baseWis, baseCha, baseInt, bonus int16) bool {
	if classType < 0 || classType > 3 {
		return false
	}
	capFor := func(base int16) int16 {
		ub := base + bonus
		if ub > classicCreateStatCap {
			ub = classicCreateStatCap
		}
		return ub
	}
	if str < baseStr || str > capFor(baseStr) ||
		dex < baseDex || dex > capFor(baseDex) ||
		con < baseCon || con > capFor(baseCon) ||
		wis < baseWis || wis > capFor(baseWis) ||
		cha < baseCha || cha > capFor(baseCha) ||
		intel < baseInt || intel > capFor(baseInt) {
		return false
	}
	return str+dex+con+wis+cha+intel == 75
}

// HandleCreateChar processes C_CreateChar (opcode 84).
// Class stat tables and initial HP/MP formulas are in Lua (scripts/character/creation.lua).
func HandleCreateChar(sess *net.Session, r *packet.Reader, deps *Deps) {
	name := r.ReadS()
	classType := int16(r.ReadC())
	sex := int16(r.ReadC())
	str := int16(r.ReadC())
	dex := int16(r.ReadC())
	con := int16(r.ReadC())
	wis := int16(r.ReadC())
	cha := int16(r.ReadC())
	intel := int16(r.ReadC())

	// Validate name
	if len(name) == 0 {
		sendCharCreateStatus(sess, charCreateInvalidName)
		return
	}

	// Validate class type: first release only classic four classes (0..3)
	if classType < 0 || classType > 3 {
		sendCharCreateStatus(sess, charCreateWrongAmount)
		return
	}

	// Validate sex
	if sex != 0 && sex != 1 {
		sendCharCreateStatus(sess, charCreateWrongAmount)
		return
	}

	// Get class data from Lua
	classData := deps.Scripting.GetCharCreateData(int(classType))
	if classData == nil {
		sendCharCreateStatus(sess, charCreateWrongAmount)
		return
	}

	// Validate stats: each must be >= base and <= base + bonus
	bonus := int16(classData.BonusAmount)
	baseStr := int16(classData.BaseSTR)
	baseDex := int16(classData.BaseDEX)
	baseCon := int16(classData.BaseCON)
	baseWis := int16(classData.BaseWIS)
	baseCha := int16(classData.BaseCHA)
	baseInt := int16(classData.BaseINT)

	// Validate stats against classic caps and total 75 (shared helper for tests).
	if !validCreateStats(classType, str, dex, con, wis, cha, intel, baseStr, baseDex, baseCon, baseWis, baseCha, baseInt, bonus) {
		sendCharCreateStatus(sess, charCreateWrongAmount)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Check name uniqueness
	exists, err := deps.CharRepo.NameExists(ctx, name)
	if err != nil {
		deps.Log.Error("檢查角色名稱", zap.Error(err))
		sendCharCreateStatus(sess, charCreateInvalidName)
		return
	}
	if exists {
		sendCharCreateStatus(sess, charCreateNameExists)
		return
	}

	// Check slot limit
	account, err := deps.AccountRepo.Load(ctx, sess.AccountName)
	if err != nil || account == nil {
		deps.Log.Error("載入帳號(建立角色)", zap.Error(err))
		sendCharCreateStatus(sess, charCreateWrongAmount)
		return
	}
	count, err := deps.CharRepo.CountByAccount(ctx, sess.AccountName)
	if err != nil {
		deps.Log.Error("計算角色數量", zap.Error(err))
		sendCharCreateStatus(sess, charCreateWrongAmount)
		return
	}
	maxSlots := deps.Config.Character.DefaultSlots + int(account.CharacterSlot)
	if count >= maxSlots {
		sendCharCreateStatus(sess, charCreateWrongAmount)
		return
	}

	// Assign GFX from Lua data
	var classID int32
	if sex == 0 {
		classID = int32(classData.MaleGFX)
	} else {
		classID = int32(classData.FemaleGFX)
	}

	// Calculate init HP/MP via Lua
	initHP := int32(deps.Scripting.CalcInitHP(int(classType), int(con)))
	initMP := int32(deps.Scripting.CalcInitMP(int(classType), int(wis)))

	// Birthday as yyyyMMdd integer
	now := time.Now()
	birthday := int32(now.Year()*10000 + int(now.Month())*100 + now.Day())

	// Build row
	row := &persist.CharacterRow{
		AccountName: sess.AccountName,
		Name:        name,
		ClassType:   classType,
		Sex:         sex,
		ClassID:     classID,
		Str:         str,
		Dex:         dex,
		Con:         con,
		Wis:         wis,
		Cha:         cha,
		Intel:       intel,
		Level:       1,
		HP:          initHP,
		MP:          initMP,
		MaxHP:       initHP,
		MaxMP:       initMP,
		AC:          10,
		X:           startX,
		Y:           startY,
		MapID:       startMapID,
		Food:        40,
		Birthday:    birthday,
	}

	// Build initial spells; saved atomically with the character via CreateWithItems.
	var initialSpells []int32
	if len(classData.InitialSpells) > 0 {
		initialSpells = make([]int32, len(classData.InitialSpells))
		for i, s := range classData.InitialSpells {
			initialSpells[i] = int32(s)
		}
	}

	// One-time starter equipment grant at character creation (flag-gated; never on login).
	// 金幣數量讀 Config.Character.StarterAdenaCount（正式預設 20,000；12/31 測試 profile 1,000,000,000）。
	var starterItems []persist.NewItemRow
	if deps.Config != nil && deps.Config.Character.StarterEquipmentEnabled {
		var err error
		starterItems, err = buildStarterEquipmentRows(classType, deps.Items, deps.Config.Character.StarterAdenaCount)
		if err != nil {
			deps.Log.Error("建立新手裝備", zap.Error(err))
			sendCharCreateStatus(sess, charCreateWrongAmount)
			return
		}
	}

	if err := deps.CharRepo.CreateWithItems(ctx, row, starterItems, initialSpells); err != nil {
		deps.Log.Error("建立角色", zap.Error(err))
		sendCharCreateStatus(sess, charCreateNameExists)
		return
	}

	deps.Log.Info(fmt.Sprintf("角色建立成功  帳號=%s  角色=%s  職業=%d  新手裝備=%d", sess.AccountName, name, classType, len(starterItems)))

	// Send success status
	sendCharCreateStatus(sess, charCreateOK)

	// Send S_NewCharPacket (opcode 127) — same structure as S_CharPacks
	sendNewCharPack(sess, row)
}

func sendCharCreateStatus(sess *net.Session, reason byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CREATE_CHARACTER_CHECK)
	w.WriteC(reason)
	w.WriteD(0) // padding
	w.WriteH(0) // padding
	sess.Send(w.Bytes())
}

func sendNewCharPack(sess *net.Session, c *persist.CharacterRow) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_NEW_CHAR_INFO)
	w.WriteS(c.Name)
	w.WriteS("") // empty clan
	w.WriteC(byte(c.ClassType))
	w.WriteC(byte(c.Sex))
	w.WriteH(uint16(c.Lawful))
	w.WriteD(c.MaxHP)
	w.WriteD(c.MaxMP)
	w.WriteC(byte(c.AC))
	w.WriteC(byte(c.Level))
	w.WriteC(byte(c.Str))
	w.WriteC(byte(c.Dex))
	w.WriteC(byte(c.Con))
	w.WriteC(byte(c.Wis))
	w.WriteC(byte(c.Cha))
	w.WriteC(byte(c.Intel))
	w.WriteC(0x00) // admin flag
	w.WriteD(c.Birthday)
	xor := byte(c.Level) ^ byte(c.Str) ^ byte(c.Dex) ^ byte(c.Con) ^ byte(c.Wis) ^ byte(c.Cha) ^ byte(c.Intel)
	w.WriteC(xor)
	sess.Send(w.Bytes())
}
