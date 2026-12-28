package main

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"time"
)

type GameState struct {
	// Identifiers
	bytes              []byte
	id                 int
	saved              bool
	frame              int32
	isSpeculativeFrame bool

	SystemStateVars

	chars     [MaxPlayerNo][]*Char
	charData  [MaxPlayerNo][]Char
	projs     [MaxPlayerNo][]*Projectile
	explods   [MaxPlayerNo][]*Explod
	chartexts [MaxPlayerNo][]*TextSprite
	charList  CharList

	allPalFX *PalFX
	bgPalFX  *PalFX

	bcStack, bcVarStack BytecodeStack
	bcVar               []BytecodeValue
	workBe              []BytecodeExp

	workpal        []uint32
	keyConfig      []KeyConfig
	joystickConfig []KeyConfig
	fightScreen    FightScreen
	round          roundRollbackState
	motif          motifRollbackState
	storyboard     Storyboard
	cgi            [MaxPlayerNo]CharGlobalInfo

	//accel                   float32
	//clsnDisplay             bool
	//debugDisplay            bool

	timerRounds []int32
	stageRef    *Stage
	stage       *Stage
	stageList   map[int32]*Stage
	stageState  stageRollbackState
	statsState  statsRollbackState
	scoreRounds [][2]float32
	sel         Select
	//stringPool      [MaxPlayerNo]StringPool // Only mutated while compiling
	dialogueFlg bool

	// FightScreen
	timerCount []int32

	commandLists  []CommandList
	matchMusicSel []*bgMusic

	memory stateMemory
}

func NewGameState() *GameState {
	return &GameState{
		id: int(time.Now().UnixMilli()),
	}
}

func (gs *GameState) LoadState() {
	// No state to load
	if gs == nil || !gs.saved {
		sys.appendToConsole(fmt.Sprintf("%v: No game state available for loading", sys.tickCount))
		return
	}

	sys.loadedState ^= 1
	m := &sys.loadMemory[sys.loadedState]
	m.reset()
	m.heapPalFX = true

	sys.SystemStateVars = gs.SystemStateVars
	sys.frameCounter = gs.frame
	sys.matchMusicSel = m.music.copyOf(gs.matchMusicSel)

	gs.loadCharData(m)
	gs.loadProjectileData(m)
	gs.loadExplodData(m)
	gs.loadCharTextData(m)
	gs.loadPalFX(m)

	sys.bcStack = m.values.copyOf(gs.bcStack)
	sys.bcVarStack = m.values.copyOf(gs.bcVarStack)
	sys.bcVar = m.values.copyOf(gs.bcVar)

	// Load the full stage only when character code can mutate its definition.
	// Otherwise restore the small gameplay-visible runtime subset.
	if gs.stage != nil {
		sys.stageList, sys.stage = cloneStageList(gs.stageList, gs.stage)
	} else {
		// A speculative round transition may have switched sys.stage to a different roundXdef entry.
		// Restore the saved stage identity before applying its lightweight runtime snapshot.
		sys.stage = gs.stageRef
		gs.stageState.Load(sys.stage)
	}

	sys.workBe = cloneExpressions(gs.workBe, m)

	//sys.accel = gs.accel
	//sys.clsnDisplay = gs.clsnDisplay
	//sys.debugDisplay = gs.debugDisplay

	sys.workpal = m.uint32s.copyOf(gs.workpal)

	sys.fightScreen = gs.fightScreen
	gs.round.load(sys.fightScreen.round)
	gs.motif.load(&sys.motif, m, gs.postMatchFlg)

	// Storyboard: only rollback-touch it when it was actually running.
	if gs.storyboard.active {
		sys.storyboard = gs.storyboard.Clone(m)
	} else {
		// If storyboard started after the save point, prevent it from continuing after rollback.
		sys.storyboard.active = false
		sys.storyboard.initialized = false
		sys.storyboard.dialogueLayers = nil
		sys.storyboard.dialoguePos = 0
	}

	for i := range sys.cgi {
		if len(gs.chars[i]) > 0 {
			sys.cgi[i] = gs.cgi[i]
		}
	}

	sys.timerRounds = m.int32s.copyOf(gs.timerRounds)

	sys.scoreRounds = m.floatPairs.copyOf(gs.scoreRounds)
	gs.statsState.load(&sys.statsLog)

	//sys.sel = gs.sel.clone(m)
	// for i := 0; i < len(sys.stringPool); i++ {
	// 	sys.stringPool[i] = gs.stringPool[i].clone(m)
	// }

	sys.motif.di.active = gs.dialogueFlg

	sys.timerCount = m.int32s.copyOf(gs.timerCount)

	// gotta keep these pointers around because they are userdata
	for i := 0; i < len(sys.commandLists); i++ {
		buffer := gs.commandLists[i].Buffer.clone(m)
		gs.commandLists[i].loadTo(sys.commandLists[i])
		sys.commandLists[i].Buffer = buffer
	}

	// Stop all sounds if they started playing after the point of the save state
	sys.markStaleSounds()
	if sys.rollback.session == nil {
		sys.dropStaleSounds()
	}

	// Log state load
	if sys.rollback.session == nil {
		sys.appendToConsole(fmt.Sprintf("%v: Game state loaded", sys.tickCount))
	}
}

func (gs *GameState) SaveState() {
	m := &gs.memory
	m.reset()

	for i := range sys.cgi {
		if len(sys.chars[i]) > 0 {
			gs.cgi[i] = sys.cgi[i]
		}
	}
	gs.saved = true
	gs.frame = sys.frameCounter
	gs.isSpeculativeFrame = sys.isSpeculativeFrame()
	gs.SystemStateVars = sys.SystemStateVars
	gs.matchMusicSel = m.music.copyOf(sys.matchMusicSel)

	gs.saveCharData(m)
	gs.saveProjectileData(m)
	gs.saveExplodData(m)
	gs.saveCharTextData(m)
	gs.savePalFX(m)

	gs.bcStack = m.values.copyOf(sys.bcStack)
	gs.bcVarStack = m.values.copyOf(sys.bcVarStack)
	gs.bcVar = m.values.copyOf(sys.bcVar)

	// A pooled GameState may still contain stage data from an older save.
	gs.stageRef = sys.stage
	gs.stage = nil
	gs.stageList = nil
	gs.stageState = stageRollbackState{}

	// Character-controlled stage mutations need the full clone.
	if sys.rollback.session != nil {
		if gs.stageCanMutate() || sys.cfg.Netplay.Rollback.SaveStageData {
			gs.stageList, gs.stage = cloneStageList(sys.stageList, sys.stage)
		} else {
			gs.stageState = sys.stage.saveRollbackState(m)
		}
	} else {
		// Save anyway if using debug keys
		gs.stageList, gs.stage = cloneStageList(sys.stageList, sys.stage)
	}

	gs.workBe = cloneExpressions(sys.workBe, m)

	//gs.accel = sys.accel
	//gs.clsnDisplay = sys.clsnDisplay
	//gs.debugDisplay = sys.debugDisplay

	gs.workpal = m.uint32s.copyOf(sys.workpal)

	gs.fightScreen = sys.fightScreen
	gs.round = sys.fightScreen.round.saveRollbackState(m)
	gs.motif = sys.motif.saveRollbackState(m, sys.postMatchFlg)

	// Storyboard: only rollback-save while active.
	if sys.storyboard.active {
		gs.storyboard = sys.storyboard.Clone(m)
	} else {
		gs.storyboard = Storyboard{}
		gs.storyboard.active = false
	}

	gs.timerRounds = m.int32s.copyOf(sys.timerRounds)
	gs.scoreRounds = m.floatPairs.copyOf(sys.scoreRounds)
	gs.statsState = sys.statsLog.saveRollbackState()

	//gs.sel = sys.sel.clone(m)
	// for i := 0; i < len(sys.stringPool); i++ {
	//		gs.stringPool[i] = sys.stringPool[i].clone(m)
	// }

	gs.dialogueFlg = sys.motif.di.active

	gs.timerCount = m.int32s.copyOf(sys.timerCount)

	gs.commandLists = m.commandLists.take(len(sys.commandLists))
	for i, cl := range sys.commandLists {
		cl.saveTo(&gs.commandLists[i], m)
		gs.commandLists[i].Buffer = cl.Buffer.clone(m)
	}

	// Log save state
	if sys.rollback.session == nil {
		sys.appendToConsole(fmt.Sprintf("%v: Game state saved", sys.tickCount))
	}
}

func (gs *GameState) savePalFX(m *stateMemory) {
	gs.allPalFX = sys.allPalFX.clone(m)
	gs.bgPalFX = sys.bgPalFX.clone(m)
}

func (gs *GameState) saveCharData(m *stateMemory) {
	for i := range sys.chars {
		gs.charData[i] = m.chars.take(len(sys.chars[i]))
		gs.chars[i] = m.charPointers.take(len(sys.chars[i]))

		for j, c := range sys.chars[i] {
			saved := &gs.charData[i][j]
			gs.chars[i][j] = c
			c.cloneTo(saved, m)
			if c.keyctrl[0] {
				saved.cmd = saveCommandLists(c.cmd, m)
			}
			for k, other := range sys.chars[i][:j] {
				if other.palfx == c.palfx {
					saved.palfx = gs.charData[i][k].palfx
					break
				}
			}
		}
	}

	// Update command sharing for chars without keyctrl
	for i := range gs.chars {
		for _, c := range gs.chars[i] {
			if !c.keyctrl[0] {
				c.cmd = gs.chars[c.playerNo][0].cmd
			}
		}
	}

	// Clone charList
	gs.charList = sys.charList.clone(m)
}

func (gs *GameState) saveProjectileData(m *stateMemory) {
	for i := range sys.projs {
		gs.projs[i] = m.projPtrs.take(len(sys.projs[i]))
		for j := 0; j < len(sys.projs[i]); j++ {
			gs.projs[i][j] = sys.projs[i][j].clone(m)
		}
	}
}

func (gs *GameState) saveExplodData(m *stateMemory) {
	for i := range sys.explods {
		gs.explods[i] = m.explodPtrs.take(len(sys.explods[i]))
		for j := 0; j < len(sys.explods[i]); j++ {
			gs.explods[i][j] = sys.explods[i][j].clone(m)
		}
	}
}

func (gs *GameState) saveCharTextData(m *stateMemory) {
	for i := range sys.chartexts {
		gs.chartexts[i] = m.textPtrs.take(len(sys.chartexts[i]))
		for j := range sys.chartexts[i] {
			gs.chartexts[i][j] = sys.chartexts[i][j].clone(m)
		}
	}
}

func (gs *GameState) loadPalFX(m *stateMemory) {
	sys.allPalFX = gs.allPalFX.clone(m)
	sys.bgPalFX = gs.bgPalFX.clone(m)
}

func (gs *GameState) loadCharData(m *stateMemory) {
	for i := 0; i < len(sys.chars); i++ {
		sys.chars[i] = m.charPointers.take(len(gs.chars[i]))
		copy(sys.chars[i], gs.chars[i])
	}

	for i := 0; i < len(sys.chars); i++ {
		for j := 0; j < len(sys.chars[i]); j++ {
			c, saved := sys.chars[i][j], &gs.charData[i][j]
			saved.cloneTo(c, m)
			if c.keyctrl[0] {
				c.cmd = loadCommandLists(saved.cmd, m)
			}
			for k := range gs.charData[i][:j] {
				if gs.charData[i][k].palfx == saved.palfx {
					c.palfx = sys.chars[i][k].palfx
					break
				}
			}
		}
	}

	for i := range sys.chars {
		for _, c := range sys.chars[i] {
			if !c.keyctrl[0] {
				c.cmd = sys.chars[c.playerNo][0].cmd
			}
		}
	}

	// Set workingChar and debugWC to the first char we find, just in case
	if c := sys.anyChar(); c != nil {
		sys.workingChar = c
		sys.workingState = &c.ss.sb
		sys.debugWC = c
	}

	sys.charList = gs.charList.clone(m)
}

func (gs *GameState) loadProjectileData(m *stateMemory) {
	for i := range gs.projs {
		sys.projs[i] = m.projPtrs.take(len(gs.projs[i]))
		for j := range gs.projs[i] {
			sys.projs[i][j] = gs.projs[i][j].clone(m)
		}
	}
}

func (gs *GameState) loadExplodData(m *stateMemory) {
	for i := range gs.explods {
		sys.explods[i] = m.explodPtrs.take(len(gs.explods[i]))
		for j := 0; j < len(gs.explods[i]); j++ {
			sys.explods[i][j] = gs.explods[i][j].clone(m)
		}
	}
}

func (gs *GameState) loadCharTextData(m *stateMemory) {
	for i := range gs.chartexts {
		sys.chartexts[i] = m.textPtrs.take(len(gs.chartexts[i]))
		for j := range gs.chartexts[i] {
			sys.chartexts[i][j] = gs.chartexts[i][j].clone(m)
		}
	}
}

func (gs *GameState) stageCanMutate() bool {
	for i := range sys.cgi {
		if sys.cgi[i].canMutateStage {
			return true
		}
	}
	return false
}

func (gs *GameState) getID() string {
	return strconv.Itoa(int(gs.id))
}

// Not to be confused with the live checksum. This one's for debugging
func (gs *GameState) Checksum() int {
	//	buf := bytes.Buffer{}
	//	enc := gob.NewEncoder(&buf)
	//	err := enc.Encode(gs)
	//	if err != nil {
	//		panic(err)
	//	}
	//	gs.bytes = buf.Bytes()
	gs.bytes = []byte(gs.String())
	h := fnv.New32a()
	h.Write(gs.bytes)
	return int(h.Sum32())
}

// Returns some state variables as a string for debugging
func (gs *GameState) String() (str string) {
	// Add match data
	str = fmt.Sprintf("MatchTime %d CurRoundTime: %d RandSeed: %d\n",
		gs.matchTime, gs.curRoundTime, gs.randseed)
	str += fmt.Sprintf("ScorePoints: %v ComboCount: %v\n",
		gs.scorePoints, gs.comboCount)
	str += fmt.Sprintf("RoundState RoundNo:%d Intro:%d WinSkipped:%t WinPoseTime:%d WinWaitTime:%d FinishType:%v SpecialFlag:0x%08x Wins:%v EffectiveLoss:%v SlowTime:%d WinTeam:%d\n",
		gs.roundNo, gs.intro, gs.winskipped, gs.winposetime, gs.winwaittime, gs.finishType,
		uint32(gs.specialFlag), gs.wins, gs.effectiveLoss, gs.slowtime, gs.winTeam)

	if gs.fightScreen.round != nil {
		round := &gs.round
		fadeoutActive := false
		fadeoutRemain := int32(0)
		if round.fadeOut != nil {
			fadeoutActive = round.fadeOut.isActive()
			fadeoutRemain = round.fadeOut.timeRemaining
		}
		str += fmt.Sprintf("RoundUI Round:%d/%d Fight:%d/%d KO:%d/%d Win:%d/%d TimerActive:%t OutroStarted:%t OutroFrameAcc:%v Shutter:%d FadeOutActive:%t FadeOutRemaining:%d\n",
			round.timers.roundDisplayPhase, round.timers.roundDisplayTimer,
			round.timers.fightDisplayPhase, round.timers.fightDisplayTimer,
			round.timers.koDisplayPhase, round.timers.koDisplayTimer,
			round.timers.winDisplayPhase, round.timers.winDisplayTimer,
			round.timers.timerActive, round.timers.outroStarted, round.timers.outroFrameAcc,
			round.timers.shutterTimer, fadeoutActive, fadeoutRemain)
	}

	// Add bytecode data
	// TODO: Every log seems to have these empty. May not be needed
	str += fmt.Sprintf("bcStack: %v\n", gs.bcStack)
	str += fmt.Sprintf("bcVarStack: %v\n", gs.bcVarStack)
	str += fmt.Sprintf("bcVar: %v\n", gs.bcVar)
	str += fmt.Sprintf("workBe: %v\n", gs.workBe)

	// Add char data
	for i := 0; i < len(gs.charData); i++ {
		for j := 0; j < len(gs.charData[i]); j++ {
			str += gs.charData[i][j].String()
			str += "\n"
		}
	}

	return
}

// Returns char status as a string for debugging
func (cs Char) String() string {
	// Save button states if char has keyctrl
	inputBufStr := "none"
	if cs.keyctrl[0] && len(cs.cmd) > 0 && cs.cmd[0].Buffer != nil {
		ib := cs.cmd[0].Buffer
		inputBufStr = fmt.Sprintf(
			"U:%d D:%d L:%d R:%d B:%d F:%d N:%d a:%d b:%d c:%d x:%d y:%d z:%d s:%d d:%d w:%d m:%d",
			ib.Ub, ib.Db, ib.Lb, ib.Rb, ib.Bb, ib.Fb, ib.Nb,
			ib.ab, ib.bb, ib.cb, ib.xb, ib.yb, ib.zb,
			ib.sb, ib.db, ib.wb, ib.mb,
		)
	}

	str := fmt.Sprintf(`Char %s
	Controller          :%d
	PlayerNo            :%d
	HelperIndex         :%d
	Life                :%d
	RedLife             :%d
	DizzyPoints         :%d
	GuardPoints         :%d
	Power               :%d
	Localcoord          :%f
	Localscl            :%f
	Pos                 :%v
	Vel                 :%v
	Facing              :%f
	Id                  :%d
	HelperId            :%d
	ParentId            :%d
	StateNo             :%d
	StateTime           :%d
	AnimNo              :%d
	Mctime              :%d
	Targets             :%v
	Preserve            :%t
	MapsActive          :%d
	CnsVar              :%v
	CnsFvar             :%v
	InputBuffer         :%s`,
		cs.name, cs.controller, cs.playerNo, cs.helperIndex,
		cs.life, cs.redLife, cs.dizzyPoints, cs.guardPoints, cs.power,
		cs.localcoord, cs.localscl,
		cs.pos, cs.vel, cs.facing,
		cs.id, cs.helperId, cs.parentId,
		cs.ss.no, cs.ss.time, cs.animNo, // Move/Statetype would require interpreting the flags so they're not worth it
		cs.mctime, cs.targets,
		cs.preserve,
		cs.mapArray.size(), cs.cnsvar, cs.cnsfvar, inputBufStr) // Dumping entire map is too verbose so we'll just log how many are active

	return str
}
