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

type LaunchResult = { pane: number?, cwd: string, native: boolean }

local function launchChat(cx: WindowCx, how: "tab" | "split", extra: string, cwdOverride: string?): LaunchResult
	local cwd = focusedCwd(cx)
	if cwdOverride ~= nil and cwdOverride ~= "" and string.sub(cwdOverride, 1, 1) == "/" then
		cwd = cwdOverride
	end
	local native = nativeAvailable()
	local command = if native then posixQuote(COMPANION) .. " --agent-block" .. extra else "opencode" .. extra
	local spec = { cwd = cwd, command = command }
	local pane: number? = nil
	if how == "split" then
		local id = cx.session:focused()
		if id ~= nil then
			pane = cx.layout:split(id, "right", spec)
		end
	end
	if pane == nil then
		pane = cx.layout:new_tab(spec)
	end
	return { pane = pane, cwd = cwd, native = native }
end

local function launch(cx: WindowCx, how: "tab" | "split", extra: string)
	local result = launchChat(cx, how, extra, nil)
	if not result.native then
		local st = cachedState
		cx:toast("info", "OpenCode: stock interface", if st ~= nil and st.state == "building" then "The native surface is still building; typing `opencode` opens it once ready." else "The native surface is not built; typing `opencode` stays stock.")
	end
	return result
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
		keys = { "ctrl+alt+o" },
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
		icon = "history",
		group = "OpenCode",
		run = function(cx: WindowCx)
			launch(cx, "tab", " --continue")
		end,
	})
	tern.command({
		id = "resume-chat",
		title = "OpenCode: Resume Chat…",
		icon = "history",
		group = "OpenCode",
		keys = { "ctrl+alt+r" },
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
		icon = "repeat",
		group = "OpenCode",
		run = function(cx: WindowCx)
			pcall(tern.kv.set, "rebuild_request", math.floor(tern.now()))
			cx:toast("info", "Rebuilding topencode…", "Background build queued; open panes keep running.")
		end,
	})

	tern.command({
		id = "review-changes",
		title = "OpenCode: Review Changes",
		icon = "branch",
		group = "OpenCode",
		run = function(cx: WindowCx)
			cx:command("review_changes")
		end,
	})

	tern.files.button({
		id = "opencode-chat",
		title = "OpenCode Chat",
		icon = "sparkles",
		run = function(files: FilesInfo, cx: WindowCx)
			local result = launchChat(cx, "tab", "", files.root)
			if not result.native then
				cx:toast("info", "OpenCode: stock interface", "The native surface is not built; typing `opencode` stays stock.")
			end
		end,
	})

	local function exportChat(how: "tab" | "split", extra: string)
		return function(cwd: string?, cx: WindowCx, _call: ExportCall): LaunchResult
			return launchChat(cx, how, extra, cwd)
		end
	end

	tern.carly.export("new_chat", {
		sig = "(cwd: string?) -> {pane: number?, cwd: string, native: boolean}",
		doc = "Open a new OpenCode chat in a tab: the native surface when built, else stock opencode. cwd defaults to the focused pane's directory.",
	}, exportChat("tab", ""))
	tern.carly.export("split_chat", {
		sig = "(cwd: string?) -> {pane: number?, cwd: string, native: boolean}",
		doc = "Open a new OpenCode chat in a split beside the focused pane. cwd defaults to the focused pane's directory.",
	}, exportChat("split", ""))
	tern.carly.export("resume_last", {
		sig = "(cwd: string?) -> {pane: number?, cwd: string, native: boolean}",
		doc = "Open the most recent OpenCode session in cwd (default: focused pane directory) in a new tab.",
	}, exportChat("tab", " --continue"))
	tern.carly.export("resume_chat", {
		sig = "(cwd: string?) -> {pane: number?, cwd: string, native: boolean}",
		doc = "Open the OpenCode resume picker in a new tab. cwd defaults to the focused pane's directory.",
	}, function(cwd: string?, cx: WindowCx, _call: ExportCall): LaunchResult
		local extra = if nativeAvailable() then " --open-resume" else " --continue"
		return launchChat(cx, "tab", extra, cwd)
	end)
	tern.carly.export("chats", {
		sig = "(cwd: string?) -> {{id: string, title: string, updatedAt: string, cwd: string, child: boolean}}",
		doc = "List OpenCode sessions in cwd (default: focused pane directory), newest first. child marks subagent sessions.",
	}, function(cwd: string?, cx: WindowCx, call: ExportCall)
		local dir: string = cwd or ""
		if dir == "" or string.sub(dir, 1, 1) ~= "/" then
			dir = focusedCwd(cx)
		end
		if not fileExistsSafe(COMPANION) then
			call:fail("topencode binary is not built yet")
			return call:wait(1000)
		end
		tern.process.run({ COMPANION, "--list-sessions", dir }, { timeout_ms = 20000 }, function(result: ProcessResult, _freshCx: WindowCx?)
			if result.status ~= 0 then
				call:fail(string.match(result.stderr or "", "[^\r\n]+") or "list-sessions failed")
				return
			end
			local ok, decoded = pcall(tern.json.decode, result.stdout or "")
			if ok then
				call:reply(decoded)
			else
				call:fail("could not parse companion output")
			end
		end)
		return call:wait(25000)
	end)
	tern.carly.context(function(cx: WindowCx): string?
		return "OpenCode native chats via plugins.opencode exports: new_chat(cwd?), split_chat(cwd?), resume_last(cwd?), resume_chat(cwd?), chats(cwd?). Focused pane cwd: " .. focusedCwd(cx)
	end)

	local function urlDecode(s: string): string
		local out = string.gsub(s, "+", " ")
		out = string.gsub(out, "%%(%x%x)", function(hex: string): string
			return string.char(tonumber(hex, 16) or 63)
		end)
		return out
	end

	tern.route.link(function(link: LinkRequest, cx: WindowCx): RouteDecision?
		local id, query = string.match(link.url, "^topencode://session/([%w_%-]+)%??(.*)$")
		if id == nil then
			return nil
		end
		local dir = string.match(query or "", "cwd=([^&]+)")
		launchChat(cx, "tab", " --session " .. posixQuote(id), if dir ~= nil then urlDecode(dir) else nil)
		return { handled = true }
	end)
end
