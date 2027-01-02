local rooms = {}

local finishTimeout = 3 * 60
local searchInterval = 5 * 60
local awayTimeout = 30 * 60
local topLayer = 2
local bright = {255, 255, 255}
local dim = {150, 150, 150}

local types = {
	{name = 'public', text = 'roompublic'},
	{name = 'friends', text = 'roomfriends'},
	{name = 'invite', text = 'roominvite'},
}

local function label(key, ...)
	return string.format(motif.title_info.connecting.text[key] or '', ...)
end

local function fitText(txt, width)
	local params = motif.title_info.connecting
	width = width * params.localcoord[1] / 320
	if textImgGetTextWidth(params.TextSpriteData, txt) * params.scale[1] <= width then
		return txt
	end
	while txt ~= '' and textImgGetTextWidth(params.TextSpriteData, txt .. '...') * params.scale[1] > width do
		local shorter = txt:gsub('[^\128-\191][\128-\191]*$', '')
		txt = shorter ~= txt and shorter or ''
	end
	return txt .. '...'
end

local function drawText(txt, x, y, align, color)
	local params = motif.title_info.connecting
	local data = params.TextSpriteData
	textImgReset(data)
	textImgSetAlign(data, align)
	textImgSetColor(data, color[1], color[2], color[3])
	textImgSetPos(data, x * params.localcoord[1] / 320, y * params.localcoord[2] / 240)
	textImgSetText(data, txt)
	textImgSetLayerno(data, topLayer)
	textImgDraw(data)
	textImgSetLayerno(data, params.layerno)
	textImgSetPos(data, params.offset[1], params.offset[2])
	textImgReset(data)
	textImgSetAlign(data, params.font[3])
	textImgSetColor(data, params.font[4], params.font[5], params.font[6], params.font[7])
end

local function draw(title, rows, footer)
	local background = motif[main.background]
	clearColor(background.bgclearcolor[1], background.bgclearcolor[2], background.bgclearcolor[3])
	bgDraw(background.BGDef, 0)
	bgDraw(background.BGDef, 1)
	local overlay = motif.title_info.connecting.overlay
	rectSetLayerno(overlay.RectData, topLayer)
	rectDraw(overlay.RectData)
	rectDraw(overlay.RectData)
	rectSetLayerno(overlay.RectData, overlay.layerno)
	drawText(title, 160, 26, 0, bright)
	for _, row in ipairs(rows) do
		local color = row.dim and dim or bright
		if row.selected then
			drawText('>', 34, row.y, 1, bright)
		end
		drawText(fitText(row.left, row.middle and 130 or row.wide and 240 or 170), 44, row.y, 1, color)
		if row.center ~= nil then
			drawText(fitText(row.center, 280), 160, row.y, 0, color)
		end
		if row.middle ~= nil then
			drawText(row.middle, 200, row.y, 0, color)
		end
		if row.right ~= nil then
			drawText(row.right, 286, row.y, -1, color)
		end
	end
	if footer ~= '' then
		drawText(footer, 160, 230, 0, bright)
	end
	main.f_preloadTick(2)
	refresh()
end

function rooms.message(txt)
	draw(label('roomtitle'), {{y = 120, left = '', center = txt}}, '')
end

local function playSound(name)
	local snd = name == 'cancel' and motif.title_info.cancel.snd or motif.title_info.cursor[name].snd
	snd = snd.default or snd
	sndPlay(motif.Snd, snd[1], snd[2])
end

local function cancelled()
	if esc() or getInput(-1, motif.title_info.menu.cancel.key) then
		playSound('cancel')
		esc(false)
		return true
	end
	return false
end

local function confirmed()
	if getInput(-1, motif.title_info.menu.done.key) then
		playSound('done')
		return true
	end
	return false
end

local function moveCursor(item, count)
	local move = 0
	if getInput(-1, motif.title_info.menu.next.key) then
		move = 1
	elseif getInput(-1, motif.title_info.menu.previous.key) then
		move = -1
	end
	if move ~= 0 and count > 1 then
		playSound('move')
		item = (item - 1 + move) % count + 1
	end
	return math.max(1, math.min(item, count))
end

local function olderRoom(a, b)
	return #a < #b or #a == #b and a < b
end

local function findMember(room, id)
	for _, member in ipairs(room.members) do
		if member.id == id then
			return member
		end
	end
	return nil
end

local function memberName(room, id)
	local member = findMember(room, id)
	return member and member.name or ''
end

local function runningMatches(room)
	local running = {}
	for _, match in ipairs(room.matches) do
		if match.playing then
			table.insert(running, match)
		end
	end
	return running
end

function rooms.isPlaying(number)
	local room = getSteamRoom()
	for _, match in ipairs(runningMatches(room)) do
		if match.number == number then
			return true
		end
	end
	return false
end

local function countPlayers(room)
	local count = 0
	for _, member in ipairs(room.members) do
		if not member.watching then
			count = count + 1
		end
	end
	return count
end

local function playMatch(room, match, seat)
	local host, guest = match.players[1], match.players[2]
	local watch = seat == 0
	local connected, _, err, cancel
	main.f_default()
	main.roomWinner = nil
	main.roomQuitter = nil
	if seat == 1 then
		connected, _, err, cancel = main.f_connect('steam', memberName(room, guest), false, match.number)
	else
		connected, _, err, cancel = main.f_connect('steam:' .. host, memberName(room, host), watch, match.number)
	end
	if connected then
		main.replayActive = watch
		if synchronize() then
			main.f_enterSyncedMenu()
		end
		main.replayActive = false
		for _ = 1, finishTimeout do
			if finishNetPlay() then
				break
			end
			rooms.message(label('roomfinish'))
		end
		err = getSessionWarning()
	end
	if not watch then
		local winner = main.roomWinner
		if not connected then
			winner = cancel and 3 - seat or 0
		elseif winner == nil and main.roomQuitter ~= nil then
			winner = 3 - main.roomQuitter
		elseif winner == nil then
			winner = err == '' and 3 - seat or seat
		end
		steamRoomResult(match.number, winner)
	end
	replayStop()
	exitNetPlay()
	exitReplay()
	esc(false)
	resetKey()
	main.f_default()
	return err or ''
end

local function status(room, member)
	if member.watching then
		return label('roomwatching')
	elseif member.match == 0 then
		return label('roomwaiting')
	elseif room.matches[member.match].playing then
		return label('roomplaying')
	end
	return label(member.ready and 'roomready' or 'roomnotready')
end

local function memberRows(room, visible)
	local rows = {}
	for i, member in ipairs(room.members) do
		if i == visible and #room.members > visible then
			table.insert(rows, {y = 34 + i * 12, left = label('roommore', #room.members - i + 1), dim = true})
			break
		end
		local place = member.watching and '-' or member.match > 0 and 'P' .. member.seat or i
		local match = member.match > 0 and room.maxMatches > 1 and label('roommatch', member.match) or nil
		table.insert(rows, {
			y = 34 + i * 12,
			left = place .. '  ' .. member.name,
			middle = match,
			right = status(room, member),
			dim = member.match == 0,
		})
	end
	return rows
end

local function betterRoom(current)
	local found, searching = getSteamRooms()
	if searching then
		return nil
	end
	for _, room in ipairs(found) do
		if room.players == 1 and room.members < room.limit and room.id ~= current.id and (not room.quick or olderRoom(room.id, current.id)) then
			return room.id
		end
	end
	return nil
end

local function joinRoom(visit, id)
	steamRoomLeave()
	visit.id, visit.own = id, id == nil
	visit.message, visit.lastMatch = '', nil
	visit.entered, visit.found = false, false
	visit.ready, visit.readied, visit.away = visit.quick, nil, 0
	visit.item, visit.timer, visit.seen = nil, 0, {}
	if visit.own then
		visit.err = steamRoomCreate(visit.type, visit.quick)
	else
		visit.err = steamRoomJoin(id, visit.quick)
	end
end

local function followInvite(visit)
	local invite = takeSteamInvite()
	if invite ~= '' and invite ~= visit.id and invite ~= getSteamRoom().id then
		visit.type, visit.quick = 'friends', nil
		joinRoom(visit, invite)
	end
end

local function currentRoom(visit)
	local room = {id = '', members = {}}
	if visit.err == '' then
		room, visit.err = getSteamRoom()
	end
	if visit.err ~= '' and visit.quick and not visit.own then
		joinRoom(visit, nil)
		return {id = '', members = {}}
	end
	return room
end

local function startMatch(visit, room, me)
	local match = room.matches[me.match]
	if match == nil or not match.playing or match.number == visit.lastMatch then
		return false
	end
	visit.lastMatch = match.number
	visit.ready = false
	if visit.entered then
		visit.message = playMatch(room, match, me.seat)
	else
		steamRoomResult(match.number, 3 - me.seat)
	end
	return true
end

local function watchMatch(visit, room, me)
	if me.match > 0 then
		return false
	end
	local running = runningMatches(room)
	local only = #running == 1 and not visit.seen[running[1].number] and running[1] or nil
	for _, match in ipairs(running) do
		visit.seen[match.number] = true
	end
	local match = visit.watch or only
	visit.watch = nil
	if match == nil then
		return false
	end
	local err = playMatch(room, match, 0)
	if err ~= '' then
		visit.message = err
	end
	return true
end

local function keepReady(visit, room, me)
	local match = room.matches[me.match]
	if visit.ready and match ~= nil and not match.playing and match.number ~= visit.readied then
		steamRoomReady(true)
		visit.readied = match.number
	end
end

local function blocksOpponent(room, me)
	local match = room.matches[me.match]
	if match == nil or match.playing or me.ready then
		return false
	end
	local opponent = findMember(room, match.players[3 - me.seat])
	if opponent == nil or not opponent.ready then
		return false
	end
	local others = false
	for _, member in ipairs(room.members) do
		if member.match == 0 and not member.watching then
			return false
		end
		others = others or member.match > 0 and member.match ~= me.match
	end
	return others
end

local function stepAside(visit, room, me)
	visit.away = blocksOpponent(room, me) and visit.away + 1 or 0
	if visit.away >= awayTimeout then
		visit.away = 0
		steamRoomWatch(true, true)
		visit.message = label('roomaway')
	end
end

local function lookForOpponent(visit, room, me)
	visit.timer = visit.timer + 1
	if not visit.quick or #room.members ~= 1 or me.watching then
		visit.found = false
		return
	end
	if visit.timer % searchInterval == 0 then
		steamRoomSearch()
		visit.found = true
	end
	local better = visit.found and betterRoom(room) or nil
	if better ~= nil then
		joinRoom(visit, better)
	end
end

local actionHandlers = {
	ready = function(visit, room, me)
		visit.ready = not me.ready
		visit.readied = room.matches[me.match].number
		steamRoomReady(visit.ready)
	end,
	watch = function(visit, _, _, match)
		visit.watch = match
	end,
	line = function(visit, _, me)
		if steamRoomWatch(not me.watching) then
			visit.ready, visit.readied = me.watching and visit.quick, nil
		else
			visit.message = label('roomwatchfull')
		end
	end,
	matches = function(_, room)
		steamRoomMatches(room.maxMatches % #room.matches + 1)
	end,
	invite = function(visit)
		if not steamRoomInvite() then
			visit.message = label('roomoverlay')
		end
	end,
}

local function roomActions(room, me)
	local actions = {}
	local running = runningMatches(room)
	local own = room.matches[me.match]
	if me.match == 0 then
		for _, match in ipairs(running) do
			local text = label('roomwatch')
			if #running > 1 then
				text = label('roomwatchmatch', memberName(room, match.players[1]), memberName(room, match.players[2]))
			end
			table.insert(actions, {name = 'watch' .. match.number, kind = 'watch', text = text, match = match})
		end
	elseif not own.playing then
		table.insert(actions, {name = 'ready', text = label(me.ready and 'roomunready' or 'roomgetready')})
	end
	if own == nil or not own.playing then
		table.insert(actions, {name = 'line', text = label(me.watching and 'roomjoinline' or 'roomspectate')})
	end
	if room.owner == me.id then
		table.insert(actions, {name = 'matches', text = label('roommatches', room.maxMatches)})
	end
	table.insert(actions, {name = 'invite', text = label('roominvitefriends')})
	table.insert(actions, {name = 'leave', text = label('roomleave')})
	return actions
end

local function selectedAction(visit, actions)
	local item
	for i, action in ipairs(actions) do
		if action.name == visit.item then
			item = i
		end
	end
	if item == nil then
		visit.item = nil
		for i, action in ipairs(actions) do
			if item == nil and (action.name == 'ready' or action.kind == 'watch' or action.name == 'invite') then
				item = i
			end
		end
	end
	local moved = moveCursor(item, #actions)
	if moved ~= item then
		visit.item = actions[moved].name
	end
	return moved
end

local function drawRoom(visit, room, me, actions, item)
	local top = 218 - (#actions - 1) * 12
	local rows = memberRows(room, math.floor((top - 46) / 12))
	for i, action in ipairs(actions) do
		table.insert(rows, {y = top + (i - 1) * 12, left = action.text, wide = true, selected = i == item, dim = i ~= item})
	end
	local footer = visit.message
	if footer == '' and countPlayers(room) < 2 then
		footer = label(visit.quick and not me.watching and 'roomquickwait' or 'roomalone')
	end
	draw(label('roomtitle'), rows, footer)
end

local function runAction(visit, room, me, action)
	visit.message = ''
	if action.name == 'leave' then
		return false
	end
	actionHandlers[action.kind or action.name](visit, room, me, action.match)
	return true
end

local function stayInRoom(visit, room, me)
	keepReady(visit, room, me)
	local played = startMatch(visit, room, me) or watchMatch(visit, room, me)
	visit.entered = true
	if played then
		return true
	end
	stepAside(visit, room, me)
	lookForOpponent(visit, room, me)
	local actions = roomActions(room, me)
	local item = selectedAction(visit, actions)
	drawRoom(visit, room, me, actions, item)
	if cancelled() then
		return false
	end
	return not confirmed() or runAction(visit, room, me, actions[item])
end

function rooms.enter(options)
	main.f_waitForPreloads(true)
	main.f_default()
	local visit = {type = options.type, quick = options.quick}
	local failed = ''
	local staying = true
	joinRoom(visit, options.id)
	while staying do
		followInvite(visit)
		local room = currentRoom(visit)
		local me = findMember(room, getSteamID())
		if visit.err ~= '' then
			failed = visit.err
			staying = false
		elseif room.id == '' or me == nil then
			draw(label('roomtitle'), {}, label('roomenter'))
			staying = not cancelled()
		else
			staying = stayInRoom(visit, room, me)
		end
	end
	steamRoomLeave()
	resetKey()
	main.f_default()
	return failed
end

function rooms.warn(err)
	if err ~= '' then
		main.f_warning(err, motif[main.group], motif[main.background])
	end
end

function rooms.host()
	local item = 1
	while true do
		if rooms.acceptInvite() then
			return
		end
		item = moveCursor(item, #types)
		local rows = {}
		for i, v in ipairs(types) do
			table.insert(rows, {y = 80 + i * 14, left = label(v.text), selected = i == item, dim = i ~= item})
		end
		draw(label('roomhost'), rows, '')
		if cancelled() then
			return
		elseif confirmed() then
			rooms.warn(rooms.enter({type = types[item].name}))
			return
		end
	end
end

local function roomRow(room, i, first, selected)
	local ping = room.ping >= 0 and label('roomping', room.ping) or ''
	return {
		y = 34 + (i - first + 1) * 14,
		left = room.name,
		middle = label('roomsize', room.members, room.limit),
		right = ping,
		selected = selected,
		dim = not selected,
	}
end

function rooms.find()
	main.f_waitForPreloads(true)
	local selected, timer, loaded = nil, 0, false
	local visible = 12
	local message, failure = steamRoomSearch(), ''
	while true do
		if rooms.acceptInvite() then
			return
		end
		local found, searching = getSteamRooms()
		loaded = loaded or not searching
		if not loaded then
			found = {}
		end
		local item = 1
		for i, room in ipairs(found) do
			if room.id == selected then
				item = i
			end
		end
		item = moveCursor(item, #found)
		selected = found[item] and found[item].id
		local first = math.max(1, item - visible + 1)
		local rows = {}
		for i = first, math.min(#found, first + visible - 1) do
			table.insert(rows, roomRow(found[i], i, first, i == item))
		end
		local footer = failure ~= '' and failure or message
		if footer == '' and #found == 0 then
			footer = label(loaded and 'roomnone' or 'roomsearch')
		end
		draw(label('roomfind'), rows, footer)
		timer = timer + 1
		if timer % searchInterval == 0 then
			message, failure = steamRoomSearch(), ''
		end
		if cancelled() then
			return
		elseif selected ~= nil and confirmed() then
			failure = rooms.enter({type = 'public', id = selected})
			message = steamRoomSearch()
			timer = 0
		end
	end
end

function rooms.quick()
	main.f_waitForPreloads(true)
	local err = steamRoomSearch()
	local found, searching = {}, true
	while err == '' and searching do
		if rooms.acceptInvite() then
			return
		end
		draw(label('roomquick'), {}, label('roomsearch'))
		if cancelled() then
			return
		end
		found, searching = getSteamRooms()
	end
	local best
	for _, room in ipairs(found) do
		if room.players > 0 and room.members < room.limit and (best == nil or room.players < best.players) then
			best = room
		end
	end
	if err == '' then
		err = rooms.enter({type = 'public', id = best and best.id, quick = true})
	end
	rooms.warn(err)
end

function rooms.acceptInvite()
	local id = not main.syncedMenu and takeSteamInvite() or ''
	if id == '' then
		return false
	end
	rooms.warn(rooms.enter({type = 'friends', id = id}))
	return true
end

return rooms
