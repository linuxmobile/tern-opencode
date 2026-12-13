--!strict

local IS_IOS = tern.runtime.os == "ios"
local IS_WINDOWS = tern.runtime.os == "windows"
local EXE = if IS_WINDOWS then ".exe" else ""
local COMPANION = tern.plugin.data .. "/bin/topencode" .. EXE

type BuildState = { state: string, detail: string, at: number }

local cachedState: BuildState? = nil
local lastChromeState = ""

local function fileExistsSafe(p: string): boolean
	if IS_IOS or p == "" then
		return false
	end
	local ok, exists = pcall(tern.fs.exists, p)
	return ok and exists == true
end

local function refreshBuildState(): BuildState?
	local ok, raw = pcall(tern.kv.get, "build_state")
	if ok and type(raw) == "table" then
		local next: BuildState = {
			state = tostring(raw.state or ""),
			detail = tostring(raw.detail or ""),
			at = tonumber(raw.at) or 0,
		}
		cachedState = next
		if next.state ~= lastChromeState then
			lastChromeState = next.state
			pcall(tern.chrome.refresh)
		end
	end
	return cachedState
end

local function scheduleStatusPoll()
	if IS_IOS then
		return
	end
	local st = refreshBuildState()
	local delay = if st ~= nil and (st.state == "building" or st.state == "checking") then 1000 else 5000
	tern.timer(delay, scheduleStatusPoll)
end

local function posixQuote(s: string): string
	return "'" .. string.gsub(s, "'", "'\\''") .. "'"
end

local function focusedCwd(cx: WindowCx): string
	local id = cx.session:focused()
	if id ~= nil then
		local pane = cx.session:pane(id)
		if pane ~= nil and pane.cwd ~= nil and pane.cwd ~= "" then
			return pane.cwd
		end
	end
	return tern.getenv("HOME") or tern.getenv("USERPROFILE") or "."
end

local function nativeAvailable(): boolean
	local st = refreshBuildState()
	local built = (st ~= nil and (st.state == "ready" or st.state == "building")) or fileExistsSafe(COMPANION)
	return built and not IS_WINDOWS
end

local function launch(cx: WindowCx, how: "tab" | "split", extra: string)
	local cwd = focusedCwd(cx)
	local command: string
	if nativeAvailable() then
		command = posixQuote(COMPANION) .. " --agent-block" .. extra
	else
		command = "opencode" .. extra
		local st = cachedState
		cx:toast("info", "OpenCode: stock interface", if st ~= nil and st.state == "building" then "The native surface is still building; typing `opencode` opens it once ready." else "The native surface is not built; typing `opencode` stays stock.")
	end
	local spec = { cwd = cwd, command = command }
	if how == "split" then
		local id = cx.session:focused()
		if id ~= nil and cx.layout:split(id, "right", spec) ~= nil then
			return
		end
	end
	cx.layout:new_tab(spec)
end

if not IS_IOS then
	pcall(tern.chrome.program_icon, "opencode", "sparkles")
	pcall(tern.chrome.program_icon, "topencode", "sparkles")

	refreshBuildState()
	tern.timer(1000, scheduleStatusPoll)

	tern.chrome.status(function(_pane: StatusPaneInfo): { StatusSegment }?
		local st = cachedState
		if st == nil then
			return nil
		end
		if st.state == "building" then
			return { { text = "Building topencode…", icon = "sparkles", tone = "accent" } }
		end
		if st.state == "error" then
			return { { text = "topencode build error", icon = "x-circle", tone = "error", command = "plugin.opencode.rebuild" } }
		end
		return nil
	end)

	tern.command({
		id = "new-chat",
		title = "OpenCode: New Chat",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			launch(cx, "tab", "")
		end,
	})
	tern.command({
		id = "split-chat",
		title = "OpenCode: Split Chat",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			launch(cx, "split", "")
		end,
	})
	tern.command({
		id = "resume-last",
		title = "OpenCode: Resume Last Chat",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			launch(cx, "tab", " --continue")
		end,
	})
	tern.command({
		id = "resume-chat",
		title = "OpenCode: Resume Chat…",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			if nativeAvailable() then
				launch(cx, "tab", " --open-resume")
			else
				launch(cx, "tab", " --continue")
			end
		end,
	})
	tern.command({
		id = "rebuild",
		title = "OpenCode: Rebuild Companion",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			pcall(tern.kv.set, "rebuild_request", math.floor(tern.now()))
			cx:toast("info", "Rebuilding topencode…", "Background build queued; open panes keep running.")
		end,
	})
end
