package main

func (anim *Animation) cloneState(m *stateMemory) *Animation {
	if anim == nil {
		return nil
	}
	result := m.animations.one()
	*result = *anim
	return result
}

func (pf *PalFX) clone(m *stateMemory) *PalFX {
	if pf == nil {
		return nil
	}
	result := m.newPalFX()
	*result = *pf
	return result
}

func (cs *CustomShader) cloneAnims(m *stateMemory) {
	if cs.name != "" {
		cs.tex1.Anim = cs.tex1.Anim.cloneState(m)
		cs.tex2.Anim = cs.tex2.Anim.cloneState(m)
	}
}

func (ai *AfterImage) clone(m *stateMemory) *AfterImage {
	if ai == nil {
		return nil
	}
	ai.palfxShared = true
	result := m.afterImages.one()
	*result = *ai
	result.imgs = m.sprites.copyOf(ai.imgs)
	return result
}

func (e *Explod) clone(m *stateMemory) *Explod {
	if e == nil {
		return nil
	}
	result := m.explods.one()
	*result = *e
	result.anim = e.anim.cloneState(m)
	result.customShader.cloneAnims(m)
	result.palfx = e.palfx.clone(m)
	result.aimg = e.aimg.clone(m)
	return result
}

func (p *Projectile) clone(m *stateMemory) *Projectile {
	if p == nil {
		return nil
	}
	result := m.projs.one()
	*result = *p
	result.anim = p.anim.cloneState(m)
	result.customShader.cloneAnims(m)
	result.palfx = p.palfx.clone(m)
	result.aimg = p.aimg.clone(m)
	return result
}

func (c *Char) cloneTo(dst *Char, m *stateMemory) {
	c.remapShared = true
	*dst = *c
	dst.anim = c.anim.cloneState(m)
	dst.animBackup = c.animBackup.cloneState(m)
	dst.shadowAnim = c.shadowAnim.cloneState(m)
	dst.reflectAnim = c.reflectAnim.cloneState(m)
	dst.customShader.cloneAnims(m)
	dst.aimg = c.aimg.clone(m)
	dst.palfx = c.palfx.clone(m)
	dst.ghv.targetedBy = m.pairs.copyOf(c.ghv.targetedBy)
	dst.children = m.int32s.copyOf(c.children)
	dst.targets = m.int32s.copyOf(c.targets)
	dst.hitdefTargets = m.int32s.copyOf(c.hitdefTargets)
	dst.hitdefTargetsBuffer = m.int32s.copyOf(c.hitdefTargetsBuffer)
	dst.enemyNearList = m.int32s.copyOf(c.enemyNearList)
	dst.p2EnemyList = m.int32s.copyOf(c.p2EnemyList)
	dst.inputShift = m.intPairs.copyOf(c.inputShift)
	dst.clsnOverrides = m.overrides.copyOf(c.clsnOverrides)
	dst.clipboardText = m.strings.copyOf(c.clipboardText)
	dst.dialogue = m.strings.copyOf(c.dialogue)
	dst.ss.ps = m.int32s.copyOf(c.ss.ps)
	dst.ss.sb.ctrlsps = m.int32s.copyOf(c.ss.sb.ctrlsps)
	dst.mapArray = c.mapArray.clone(&m.float32s)
	dst.cnsvar = c.cnsvar.clone(&m.int32s)
	dst.cnsfvar = c.cnsfvar.clone(&m.float32s)
	dst.cnssysvar = c.cnssysvar.clone(&m.int32s)
	dst.cnssysfvar = c.cnssysfvar.clone(&m.float32s)
}

func (cl *CharList) clone(m *stateMemory) (result CharList) {
	cl.idMapShared = true
	result = *cl
	result.creationOrder = m.charPointers.copyOf(cl.creationOrder)
	result.runOrder = m.charPointers.copyOf(cl.runOrder)
	return
}

func (ib *InputBuffer) clone(m *stateMemory) *InputBuffer {
	if ib == nil {
		return nil
	}
	result := m.buffers.one()
	*result = *ib
	if ib.InputReader != nil {
		result.InputReader = m.readers.one()
		*result.InputReader = *ib.InputReader
	}
	return result
}

func (cl *CommandList) saveTo(dst *CommandList, m *stateMemory) {
	cl.pack()
	*dst = *cl
	if s := cl.state; s != nil {
		dst.saved = commandState{m.commands.copyOf(s.timers), m.bools.copyOf(s.completed), m.int32s.copyOf(s.stepTimers), m.bools.copyOf(s.busy)}
	}
}

func (cl *CommandList) loadTo(dst *CommandList) {
	*dst = *cl
	dst.saved = commandState{}
	if s := cl.state; s != nil {
		copy(s.timers, cl.saved.timers)
		copy(s.completed, cl.saved.completed)
		copy(s.stepTimers, cl.saved.stepTimers)
		copy(s.busy, cl.saved.busy)
	}
}

func saveCommandLists(src []CommandList, m *stateMemory) []CommandList {
	if len(src) == 0 {
		return src
	}
	dst := m.commandLists.take(len(src))
	buffer := src[0].Buffer.clone(m)
	for i := range src {
		src[i].saveTo(&dst[i], m)
		dst[i].Buffer = buffer
	}
	return dst
}

func loadCommandLists(src []CommandList, m *stateMemory) []CommandList {
	if len(src) == 0 {
		return src
	}
	dst := m.commandLists.take(len(src))
	buffer := src[0].Buffer.clone(m)
	for i := range src {
		src[i].loadTo(&dst[i])
		dst[i].Buffer = buffer
	}
	return dst
}

func cloneExpressions(src []BytecodeExp, m *stateMemory) []BytecodeExp {
	dst := m.expressions.copyOf(src)
	for i := range src {
		dst[i] = m.opcodes.copyOf(src[i])
	}
	return dst
}

type roundTimers struct {
	roundDisplayTimer, roundDisplayPhase int32
	fightDisplayTimer, fightDisplayPhase int32
	koDisplayTimer, koDisplayPhase       int32
	winDisplayTimer, winDisplayPhase     int32
	outroStarted                         bool
	outroFrameAcc                        float32
	timerActive                          bool
	shutterTimer                         int32
}

type roundRollbackState struct {
	timers          roundTimers
	winTypeTimers   [WT_NumTypes * 2]int32
	counts          []int32
	anims           []Animation
	fadeIn, fadeOut *Fade
}

func (ro *FightScreenRound) announcements() []*AnimTextSnd {
	if ro.parts != nil {
		return ro.parts
	}
	parts := []*AnimTextSnd{&ro.round_default, &ro.round_single, &ro.round_final, &ro.fight, &ro.ko, &ro.dko, &ro.to, &ro.drawgame}
	for i := range ro.round {
		parts = append(parts, &ro.round[i])
	}
	for i := range ro.win {
		for side := range ro.win[i].text {
			parts = append(parts, &ro.win[i].text[side], &ro.aiLose[i].text[side], &ro.aiWin[i].text[side])
		}
	}
	ro.parts = parts
	return parts
}

func (ro *FightScreenRound) saveRollbackState(m *stateMemory) (result roundRollbackState) {
	if ro == nil {
		return
	}
	result.timers = ro.roundTimers
	for i := range ro.winType {
		result.winTypeTimers[i] = ro.winType[i].timer
	}
	parts := ro.announcements()
	result.counts = m.int32s.take(len(parts))
	anims := 0
	for i, part := range parts {
		result.counts[i] = part.cnt
		if part.animLayout.HasAnim() {
			anims++
		}
	}
	result.anims = m.animations.take(anims)[:0]
	for _, part := range parts {
		if part.animLayout.HasAnim() {
			result.anims = append(result.anims, *part.animLayout.anim)
		}
	}
	result.fadeIn, result.fadeOut = ro.fadeIn.Clone(), ro.fadeOut.Clone()
	return
}

func (state *roundRollbackState) load(ro *FightScreenRound) {
	if ro == nil {
		return
	}
	ro.roundTimers = state.timers
	for i := range ro.winType {
		ro.winType[i].timer = state.winTypeTimers[i]
	}
	anims := state.anims
	for i, part := range ro.announcements() {
		part.cnt = state.counts[i]
		if part.animLayout.HasAnim() {
			*part.animLayout.anim = anims[0]
			anims = anims[1:]
		}
	}
	ro.fadeIn, ro.fadeOut = state.fadeIn.Clone(), state.fadeOut.Clone()
}

// Background fields that are either exposed through StageBGVar or affect their future values.
type stageRollbackBgState struct {
	bga      bgAction
	actionno int32
	enabled  bool
}

// Subset that is authoritative even when character code cannot modify the stage definition.
type stageRollbackState struct {
	stageTime int32
	bga       bgAction
	bgmState  BGMState
	bg        []stageRollbackBgState
}

func (s *Stage) saveRollbackState(m *stateMemory) (result stageRollbackState) {
	if s == nil {
		return
	}

	result.stageTime = s.stageTime
	result.bga = s.bga
	result.bgmState = s.bgmState
	result.bg = m.stageBgs.take(len(s.bg))
	for i, bg := range s.bg {
		if bg == nil {
			result.bg[i] = stageRollbackBgState{}
			continue
		}
		result.bg[i] = stageRollbackBgState{
			bga:      bg.bga,
			actionno: bg.actionno,
			enabled:  bg.enabled,
		}
	}
	return
}

func (ss *stageRollbackState) Load(s *Stage) {
	if ss == nil || s == nil {
		return
	}

	s.stageTime = ss.stageTime
	s.bga = ss.bga
	s.bgmState = ss.bgmState
	for i := range ss.bg {
		if i >= len(s.bg) {
			break
		}
		if s.bg[i] == nil {
			continue
		}
		s.bg[i].bga = ss.bg[i].bga
		s.bg[i].actionno = ss.bg[i].actionno
		s.bg[i].enabled = ss.bg[i].enabled
	}
}

// cloneStageList snapshots all loaded stage definitions as one object graph.
// Multiple roundXdef entries may alias the same Stage, so preserve pointer identity.
func cloneStageList(src map[int32]*Stage, active *Stage) (map[int32]*Stage, *Stage) {
	result := make(map[int32]*Stage, len(src))
	cloned := make(map[*Stage]*Stage, len(src)+1)
	cloneOne := func(s *Stage) *Stage {
		if s == nil {
			return nil
		}
		if c, ok := cloned[s]; ok {
			return c
		}
		c := s.Clone()
		cloned[s] = c
		return c
	}
	for k, s := range src {
		result[k] = cloneOne(s)
	}
	return result, cloneOne(active)
}

func (s *Stage) Clone() *Stage {
	result := &Stage{}
	*result = *s

	// Clone attached char def
	result.attachedchardef = make([]string, len(s.attachedchardef), len(s.attachedchardef))
	copy(result.attachedchardef, s.attachedchardef)

	// Clone constants
	result.constants = make(map[string]float32, len(s.constants))
	for k, v := range s.constants {
		result.constants[k] = v
	}

	// Stage animation definitions are immutable after loading. Runtime BG
	// animations are separate Animation objects cloned below.
	result.animTable = s.animTable

	// Clone backgrounds and rebuild mapping
	bgMap := make(map[*backGround]*backGround, len(s.bg))
	result.bg = make([]*backGround, len(s.bg), len(s.bg))
	for i, oldbg := range s.bg {
		newbg := &backGround{}
		*newbg = *oldbg
		if oldbg.anim != nil {
			animCopy := *oldbg.anim
			newbg.anim = &animCopy
		}
		result.bg[i] = newbg
		bgMap[oldbg] = newbg
	}

	// Clone bgCtrl and point them to the cloned BG's
	result.bgc = make([]bgCtrl, len(s.bgc), len(s.bgc))
	for i, oldbgc := range s.bgc {
		newbgc := oldbgc
		newbgc.bg = make([]*backGround, len(oldbgc.bg), len(oldbgc.bg))
		for j, oldbg := range oldbgc.bg {
			newbgc.bg[j] = bgMap[oldbg]
		}
		result.bgc[i] = newbgc
	}

	return result
}

/*func (s Select) Clone(m *stateMemory) (result Select) {
	result = s

	// Copy selected (mutable; slices)
	for side := 0; side < len(s.selected); side++ {
		if s.selected[side] == nil {
			result.selected[side] = nil
			continue
		}
		if a != nil {
			result.selected[side] = make([][2]int, len(s.selected[side]), len(s.selected[side]))
		} else {
			result.selected[side] = make([][2]int, len(s.selected[side]))
		}
		copy(result.selected[side], s.selected[side])
	}

	// Copy overwrite map headers (maps are reference types)
	if s.cdefOverwrite != nil {
		result.cdefOverwrite = make(map[int]string, len(s.cdefOverwrite))
		for k, v := range s.cdefOverwrite {
			result.cdefOverwrite[k] = v
		}
	}

	// Copy music map header and candidate slices.
	// The *bgMusic entries themselves are treated as immutable; copying pointers is enough.
	if s.music != nil {
		result.music = make(Music, len(s.music))
		for k, lst := range s.music {
			if lst == nil {
				result.music[k] = nil
			continue
			}
			var nlst []*bgMusic
			if a != nil {
				nlst = make([]*bgMusic, len(lst), len(lst))
			} else {
				nlst = make([]*bgMusic, len(lst))
			}
			copy(nlst, lst)
			result.music[k] = nlst
		}
	}

	// gameParams should never be nil during fight code paths.
	// Keep the existing pointer (stable), but defensively initialize if needed.
	if result.gameParams == nil {
		result.gameParams = newGameParams()
	}

	return result
}*/

func (ts *TextSprite) clone(m *stateMemory) *TextSprite {
	if ts == nil {
		return nil
	}
	dst := m.texts.one()
	*dst = *ts

	// Only copy references that shallow copy poorly, as needed.
	if ts.params != nil {
		dst.params = make([]interface{}, len(ts.params))
		copy(dst.params, ts.params)
	}
	if ts.palfx != nil {
		dst.palfx = ts.palfx.clone(m)
	}
	return dst
}

func (fa *Fade) Clone() *Fade {
	if fa == nil {
		return nil
	}
	result := &Fade{}
	*result = *fa
	// Avoid sharing animation state between saved states.
	if fa.animData != nil {
		// Anim has Copy() in the codebase and is already used for UI anim duplication.
		result.animData = fa.animData.Copy()
	}
	return result
}

/*func (me *MotifMenu) Clone(m *stateMemory) (result MotifMenu) {
	result = *me
	return
}*/

/*func (ch *MotifChallenger) Clone(m *stateMemory) (result MotifChallenger) {
	result = *ch
	return
}*/

func (co *MotifContinue) Clone() (result MotifContinue) {
	result = *co
	if co.counts != nil {
		result.counts = make([]string, len(co.counts), len(co.counts))
		copy(result.counts, co.counts)
	}
	return
}

func cloneDialogueToken(t DialogueToken) DialogueToken {
	result := t
	if t.value != nil {
		result.value = make([]interface{}, len(t.value))
		copy(result.value, t.value)
	}
	return result
}

func cloneDialogueParsedLine(src DialogueParsedLine) (result DialogueParsedLine) {
	result = src
	if src.tokens != nil {
		result.tokens = make(map[int][]DialogueToken, len(src.tokens))
		for k, toks := range src.tokens {
			if toks == nil {
				continue
			}
			dst := make([]DialogueToken, len(toks), len(toks))
			for i := 0; i < len(toks); i++ {
				dst[i] = cloneDialogueToken(toks[i])
			}
			result.tokens[k] = dst
		}
	}
	return
}

/*func (de *MotifDemo) Clone(m *stateMemory) (result MotifDemo) {
	result = *de
	return
}*/

func (di *MotifDialogue) Clone() (result MotifDialogue) {
	result = *di
	if di.parsed != nil {
		result.parsed = make([]DialogueParsedLine, len(di.parsed), len(di.parsed))
		for i := 0; i < len(di.parsed); i++ {
			result.parsed[i] = cloneDialogueParsedLine(di.parsed[i])
		}
	}
	return
}

/*func (vi *MotifVictory) Clone(m *stateMemory) (result MotifVictory) {
	result = *vi
	return
}*/

func (rr *rankingRow) Clone(m *stateMemory) (result rankingRow) {
	result = *rr
	if rr.pals != nil {
		result.pals = make([]int32, len(rr.pals), len(rr.pals))
		copy(result.pals, rr.pals)
	}
	if rr.chars != nil {
		result.chars = make([]string, len(rr.chars), len(rr.chars))
		copy(result.chars, rr.chars)
	}
	// Per-slot anim state must not be shared between saved states.
	if rr.bgs != nil {
		result.bgs = make([]*Anim, len(rr.bgs), len(rr.bgs))
		for i := 0; i < len(rr.bgs); i++ {
			if rr.bgs[i] != nil {
				result.bgs[i] = rr.bgs[i].Copy()
			}
		}
	}
	if rr.faces != nil {
		result.faces = make([]*Anim, len(rr.faces), len(rr.faces))
		for i := 0; i < len(rr.faces); i++ {
			if rr.faces[i] != nil {
				result.faces[i] = rr.faces[i].Copy()
			}
		}
	}
	// Per-row TextSprites
	result.rankData = rr.rankData.clone(m)
	result.resultData = rr.resultData.clone(m)
	result.nameData = rr.nameData.clone(m)
	result.rankDataActive = rr.rankDataActive.clone(m)
	result.rankDataActive2 = rr.rankDataActive2.clone(m)
	result.resultDataActive = rr.resultDataActive.clone(m)
	result.resultDataActive2 = rr.resultDataActive2.clone(m)
	result.nameDataActive = rr.nameDataActive.clone(m)
	result.nameDataActive2 = rr.nameDataActive2.clone(m)
	return
}

func (hi *MotifHiscore) Clone(m *stateMemory) (result MotifHiscore) {
	result = *hi
	if hi.rows != nil {
		result.rows = make([]rankingRow, len(hi.rows), len(hi.rows))
		for i := 0; i < len(hi.rows); i++ {
			result.rows[i] = hi.rows[i].Clone(m)
		}
	}
	if hi.letters != nil {
		result.letters = make([]int, len(hi.letters), len(hi.letters))
		copy(result.letters, hi.letters)
	}
	return
}

func (wi *MotifWin) Clone() (result MotifWin) {
	result = *wi

	if wi.keyCancel != nil {
		result.keyCancel = make([]string, len(wi.keyCancel), len(wi.keyCancel))
		copy(result.keyCancel, wi.keyCancel)
	}
	for i := 0; i < 4; i++ {
		if wi.p1States[i] != nil {
			result.p1States[i] = make([]int32, len(wi.p1States[i]), len(wi.p1States[i]))
			copy(result.p1States[i], wi.p1States[i])
		}
		if wi.p2States[i] != nil {
			result.p2States[i] = make([]int32, len(wi.p2States[i]), len(wi.p2States[i]))
			copy(result.p2States[i], wi.p2States[i])
		}
	}
	return
}

type motifRollbackState struct {
	config          *Motif
	ch              MotifChallenger
	co              MotifContinue
	de              MotifDemo
	di              MotifDialogue
	vi              MotifVictory
	wi              MotifWin
	hi              MotifHiscore
	me              MotifMenu
	fadeIn, fadeOut *Fade
	fadePolicy      FadeStartPolicy
}

func (m *Motif) saveRollbackState(mem *stateMemory, postMatch bool) (result motifRollbackState) {
	if m.modified || sys.rollback.motif == nil {
		config := *m
		result.config = &config
	}
	result.ch, result.de, result.me = m.ch, m.de, m.me
	result.co, result.vi, result.hi, result.wi = m.co, m.vi, m.hi, m.wi
	result.di = m.di.Clone()
	if postMatch {
		result.co, result.hi, result.wi = m.co.Clone(), m.hi.Clone(mem), m.wi.Clone()
	}
	result.fadeIn, result.fadeOut, result.fadePolicy = m.fadeIn.Clone(), m.fadeOut.Clone(), m.fadePolicy
	return
}

func (state *motifRollbackState) load(m *Motif, mem *stateMemory, postMatch bool) {
	if state.config != nil {
		*m = *state.config
	} else if m.modified {
		*m = *sys.rollback.motif
	}
	m.ch, m.de, m.me = state.ch, state.de, state.me
	m.co, m.vi, m.hi, m.wi = state.co, state.vi, state.hi, state.wi
	m.di = state.di.Clone()
	if postMatch {
		m.co, m.hi, m.wi = state.co.Clone(), state.hi.Clone(mem), state.wi.Clone()
	}
	m.fadeIn, m.fadeOut, m.fadePolicy = state.fadeIn.Clone(), state.fadeOut.Clone(), state.fadePolicy
}

// Music tables are treated as immutable during a match; for storyboard we only need
// to isolate map/slice headers so saved states don't alias if something rebuilds them.
// The *bgMusic entries themselves are treated as immutable; copying pointers is enough.
func cloneMusicMapShallow(src Music) Music {
	if src == nil {
		return nil
	}
	dst := make(Music, len(src))
	for k, lst := range src {
		if lst == nil {
			dst[k] = nil
			continue
		}
		nlst := make([]*bgMusic, len(lst), len(lst))
		copy(nlst, lst)
		dst[k] = nlst
	}
	return dst
}

// Storyboard.Clone:
// - Only meant to be used when storyboard is active (caller gates it).
// - Deep-copies runtime-mutated per-layer state (Anim/Text + typewriter fields).
// - Keeps static resources shared (IniFile/Sff/Snd/Fnt/Model/At/etc).
// - Rebuilds derived dialogue queue so pointers point into the cloned layer maps.
func (s *Storyboard) Clone(m *stateMemory) (result Storyboard) {
	if s == nil {
		return Storyboard{}
	}

	// Shallow copy keeps static resources shared.
	result = *s

	// sceneKeys is mutated/rebuilt; don't alias.
	if s.sceneKeys != nil {
		result.sceneKeys = make([]string, len(s.sceneKeys), len(s.sceneKeys))
		copy(result.sceneKeys, s.sceneKeys)
	}

	// We'll rebuild this cache after cloning.
	result.dialogueLayers = nil

	// Deep copy per-scene runtime state.
	if s.Scene != nil {
		result.Scene = make(map[string]*SceneProperties, len(s.Scene))
		for sceneKey, sp := range s.Scene {
			if sp == nil {
				result.Scene[sceneKey] = nil
				continue
			}

			nsp := &SceneProperties{}
			*nsp = *sp

			// Layer map (runtime state lives here)
			if sp.Layer != nil {
				nsp.Layer = make(map[string]*LayerProperties, len(sp.Layer))
				for layerKey, lp := range sp.Layer {
					if lp == nil {
						nsp.Layer[layerKey] = nil
						continue
					}

					nlp := &LayerProperties{}
					*nlp = *lp

					// Anim runtime state must not be shared across saved states.
					if lp.AnimData != nil {
						nlp.AnimData = lp.AnimData.Copy()
					}

					// TextSprite runtime state must not be shared across saved states.
					nlp.TextSpriteData = lp.TextSpriteData.clone(m)

					// typedLen/charDelayCounter/lineFullyRendered are plain fields copied above.
					nsp.Layer[layerKey] = nlp
				}
			}

			// Sound map isn't mutated during playback, but map header is a reference type.
			if sp.Sound != nil {
				nsp.Sound = make(map[string]*SoundProperties, len(sp.Sound))
				for soundKey, sv := range sp.Sound {
					if sv == nil {
						nsp.Sound[soundKey] = nil
						continue
					}
					ns := &SoundProperties{}
					*ns = *sv
					nsp.Sound[soundKey] = ns
				}
			}

			// Per-scene music config (treat bgMusic entries as immutable).
			nsp.Music = cloneMusicMapShallow(sp.Music)

			if sp.Bg.BGDef != nil {
				nbg := &BGDef{}
				*nbg = *sp.Bg.BGDef
				nsp.Bg.BGDef = nbg
			}

			result.Scene[sceneKey] = nsp
		}
	}

	// Rebuild dialogue queue so it points into the cloned maps.
	if len(result.sceneKeys) == 0 && result.Scene != nil {
		result.sceneKeys = SortedKeys(result.Scene)
	}
	if len(result.sceneKeys) > 0 &&
		result.currentSceneIndex >= 0 &&
		result.currentSceneIndex < len(result.sceneKeys) {
		sceneKey := result.sceneKeys[result.currentSceneIndex]
		if sp, ok := result.Scene[sceneKey]; ok && sp != nil {
			pos := result.dialoguePos
			result.buildDialogueQueue(sp)
			result.dialoguePos = pos
			result.syncDialoguePosToTime()
		}
	}

	return result
}
