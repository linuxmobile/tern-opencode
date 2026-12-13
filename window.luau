--!strict

local IS_IOS = tern.runtime.os == "ios"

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

local function launch(cx: WindowCx, how: "tab" | "split", command: string)
	local spec = { cwd = focusedCwd(cx), command = command }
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

	tern.command({
		id = "new-chat",
		title = "OpenCode: New Chat",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			launch(cx, "tab", "opencode")
		end,
	})
	tern.command({
		id = "split-chat",
		title = "OpenCode: Split Chat",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			launch(cx, "split", "opencode")
		end,
	})
	tern.command({
		id = "resume-last",
		title = "OpenCode: Resume Last Chat",
		icon = "sparkles",
		group = "OpenCode",
		run = function(cx: WindowCx)
			launch(cx, "tab", "opencode --continue")
		end,
	})
end
