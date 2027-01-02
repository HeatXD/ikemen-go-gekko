local rooms = {}

local finishTimeout = 3 * 60
local searchInterval = 5 * 60
local visibleRows = 11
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
		drawText(fitText(row.left, row.middle and 130 or 170), 44, row.y, 1, color)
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

local function findSeat(room)
	for i, member in ipairs(room.members) do
		if member.id == getSteamID() then
			return member.watching and math.max(i, 3) or i
		end
	end
	return nil
end

local function isWatching(room)
	for _, member in ipairs(room.members) do
		if member.id == getSteamID() then
			return member.watching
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

local function playMatch(room, seat)
	local opponent = room.members[1]
	local connected, _, err, cancel
	main.f_default()
	main.roomWinner = nil
	main.roomQuitter = nil
	if seat == 1 then
		connected, _, err, cancel = main.f_connect('steam', room.members[2].name, false, room.match)
	else
		connected, _, err, cancel = main.f_connect('steam:' .. opponent.id, opponent.name, seat > 2, room.match)
	end
	if connected then
		main.replayActive = seat > 2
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
	if seat <= 2 then
		local winner = main.roomWinner
		if not connected then
			winner = cancel and 3 - seat or 0
		elseif winner == nil and main.roomQuitter ~= nil then
			winner = 3 - main.roomQuitter
		elseif winner == nil then
			winner = err == '' and 3 - seat or seat
		end
		steamRoomResult(room.match, winner)
	end
	replayStop()
	exitNetPlay()
	exitReplay()
	esc(false)
	resetKey()
	main.f_default()
	return err or ''
end

local function status(room, seat, member)
	if member.watching then
		return label('roomwatching')
	end
	if seat <= 2 then
		if room.playing then
			return label('roomplaying')
		end
		return label(member.ready and 'roomready' or 'roomnotready')
	end
	return label('roomwaiting')
end

local function memberRows(room)
	local rows = {}
	for i, member in ipairs(room.members) do
		if i == visibleRows and #room.members > visibleRows then
			table.insert(rows, {y = 34 + i * 12, left = label('roommore', #room.members - i + 1), dim = true})
			break
		end
		table.insert(rows, {
			y = 34 + i * 12,
			left = (member.watching and '-' or (i <= 2 and 'P' or '') .. i) .. '  ' .. member.name,
			right = status(room, i, member),
			dim = member.watching or i > 2,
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
	visit.entered, visit.ready, visit.found = false, false, false
	visit.item, visit.timer = 1, 0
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

local function startMatch(visit, room, seat)
	visit.lastMatch = room.match
	if seat <= 2 and not visit.entered then
		steamRoomResult(room.match, 3 - seat)
	else
		visit.message = playMatch(room, seat)
	end
end

local function lookForOpponent(visit, room, seat)
	visit.timer = visit.timer + 1
	if not visit.quick or seat ~= 1 or countPlayers(room) ~= 1 then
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

local function roomActions(room, seat)
	local actions = {}
	if room.playing then
		if seat > 2 then
			table.insert(actions, 'roomwatch')
		end
	elseif seat <= 2 then
		table.insert(actions, room.members[seat].ready and 'roomunready' or 'roomgetready')
	end
	if not room.playing or seat > 2 then
		table.insert(actions, isWatching(room) and 'roomjoinline' or 'roomspectate')
	end
	table.insert(actions, 'roominvitefriends')
	table.insert(actions, 'roomleave')
	return actions
end

local function drawRoom(visit, room, seat, actions)
	local rows = memberRows(room)
	for i, action in ipairs(actions) do
		table.insert(rows, {y = 170 + i * 12, left = label(action), selected = i == visit.item, dim = i ~= visit.item})
	end
	local footer = visit.message
	if footer == '' and countPlayers(room) < 2 then
		footer = label(visit.quick and seat == 1 and 'roomquickwait' or 'roomalone')
	end
	draw(label('roomtitle'), rows, footer)
end

local function runAction(visit, action)
	visit.message = ''
	if action == 'roomwatch' then
		visit.lastMatch = nil
	elseif action == 'roomspectate' or action == 'roomjoinline' then
		steamRoomWatch(action == 'roomspectate')
	elseif action == 'roominvitefriends' then
		if not steamRoomInvite() then
			visit.message = label('roomoverlay')
		end
	elseif action ~= 'roomleave' then
		steamRoomReady(action == 'roomgetready')
	end
	return action ~= 'roomleave'
end

local function stayInRoom(visit, room, seat)
	if visit.quick and not visit.ready then
		steamRoomReady(true)
	end
	visit.ready = true
	if room.playing and room.match ~= visit.lastMatch then
		startMatch(visit, room, seat)
	end
	visit.entered = true
	lookForOpponent(visit, room, seat)
	local actions = roomActions(room, seat)
	visit.item = moveCursor(visit.item, #actions)
	drawRoom(visit, room, seat, actions)
	if cancelled() then
		return false
	end
	return not confirmed() or runAction(visit, actions[visit.item])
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
		local seat = findSeat(room)
		if visit.err ~= '' then
			failed = visit.err
			staying = false
		elseif room.id == '' or seat == nil then
			draw(label('roomtitle'), {}, label('roomenter'))
			staying = not cancelled()
		else
			staying = stayInRoom(visit, room, seat)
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
