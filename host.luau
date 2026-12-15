--!strict

local IS_IOS = tern.runtime.os == "ios"
local IS_WINDOWS = tern.runtime.os == "windows"
local EXE = if IS_WINDOWS then ".exe" else ""
local PATH_SEP = if IS_WINDOWS then ";" else ":"

local BIN_DIR = tern.plugin.data .. "/bin"
local SHIM_DIR = tern.plugin.data .. "/shims"
local COMPANION = BIN_DIR .. "/topencode" .. EXE
local SHIM = SHIM_DIR .. "/opencode" .. EXE
local STAMP_FILE = BIN_DIR .. "/build-stamp.txt"

local shimReady = false
local building = false
local unloaded = false
local cachedOpencodeBin: string? = nil
local cachedGoBin: string? = nil
local INHERITED_PATH = tern.getenv("PATH") or ""

local function posixQuote(s: string): string
	return "'" .. string.gsub(s, "'", "'\\''") .. "'"
end

local SHELLS = { sh = true, bash = true, zsh = true, fish = true, dash = true, ksh = true }

local function isShell(program: string): boolean
	local base = string.match(program, "([^/\\]+)$") or program
	return SHELLS[base] == true
end

local function fileExistsSafe(p: string): boolean
	if IS_IOS then
		return false
	end
	local ok, exists = pcall(tern.fs.exists, p)
	return ok and exists == true
end

local function isInsidePluginData(p: string): boolean
	local clean = string.lower((string.gsub(p, "\\", "/")))
	local data = string.lower((string.gsub(tern.plugin.data, "\\", "/")))
	data = string.gsub(data, "/+$", "")
	return clean == data or string.sub(clean, 1, #data + 1) == data .. "/"
end

local function splitPath(raw: string): { string }
	local out: { string } = {}
	for entry in string.gmatch(raw, if IS_WINDOWS then "[^;]+" else "[^:]+") do
		local cleaned = if IS_WINDOWS then string.gsub(entry, '^"(.*)"$', "%1") else entry
		if string.sub(cleaned, 1, 1) == "/" or (IS_WINDOWS and string.match(cleaned, "^%a:[/\\]")) then
			table.insert(out, cleaned)
		end
	end
	return out
end

local function homeDir(): string
	return tern.getenv("HOME") or tern.getenv("USERPROFILE") or ""
end

local function locate(envOverride: string, names: { string }, extraDirs: { string }, skipPluginData: boolean): string?
	local override = tern.getenv(envOverride)
	if override ~= nil and override ~= "" and fileExistsSafe(override) then
		return override
	end
	local dirs = splitPath(INHERITED_PATH)
	for _, dir in extraDirs do
		table.insert(dirs, dir)
	end
	for _, dir in dirs do
		if not (skipPluginData and isInsidePluginData(dir)) then
			for _, name in names do
				local candidate = dir .. "/" .. name .. EXE
				if fileExistsSafe(candidate) then
					return candidate
				end
			end
		end
	end
	return nil
end

local function locateOpencode(): string?
	if cachedOpencodeBin ~= nil then
		return cachedOpencodeBin
	end
	local home = homeDir()
	local bin = locate("TOPENCODE_OPENCODE_BIN", { "opencode" }, {
		home .. "/.local/bin", home .. "/.opencode/bin", home .. "/.cargo/bin",
		"/usr/local/bin", "/usr/bin", "/opt/homebrew/bin",
	}, true)
	cachedOpencodeBin = bin
	return bin
end

local function locateGo(): string?
	if cachedGoBin ~= nil then
		return cachedGoBin
	end
	local home = homeDir()
	local goroot = tern.getenv("GOROOT")
	local dirs: { string } = {
		home .. "/.local/go/bin", "/usr/local/go/bin", home .. "/go/bin",
		"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin",
	}
	if goroot ~= nil and goroot ~= "" then
		table.insert(dirs, 1, goroot .. "/bin")
	end
	local go = locate("TOPENCODE_GO_BIN", { "go" }, dirs, false)
	cachedGoBin = go
	return go
end

local function pluginVersion(): string
	local ok, raw = pcall(tern.fs.read, tern.plugin.dir .. "/plugin.toml", 64 * 1024)
	if ok and type(raw) == "string" then
		for line in string.gmatch(raw, "[^\r\n]+") do
			local ver = string.match(line, '^%s*version%s*=%s*"([^"]+)"')
			if ver ~= nil then
				return ver
			end
		end
	end
	return "0.0.0"
end

local function publish(state: string, text: string)
	pcall(tern.kv.set, "build_state", { state = state, detail = text, at = math.floor(tern.now()) })
	pcall(tern.chrome.refresh)
end

local function goToolchainVersion(): string
	local goBin = locateGo()
	if goBin == nil then
		return "no-go"
	end
	local goroot = tern.getenv("GOROOT") or ""
	if goroot == "" then
		goroot = string.match(goBin, "^(.*)[/\\]bin[/\\]go$") or ""
	end
	if goroot == "" then
		return "unknown"
	end
	local ok, raw = pcall(tern.fs.read, goroot .. "/VERSION", 4096)
	if ok and type(raw) == "string" then
		return (string.match(raw, "^([^\r\n]+)") or raw)
	end
	return "unknown"
end

local function sourceStamp(): string
	local parts: { string } = { tern.runtime.os, pluginVersion(), goToolchainVersion() }
	local files = { "plugin.toml", "go.mod", "go.sum" }
	local ok, names = pcall(tern.fs.list, tern.plugin.dir .. "/cmd/topencode")
	if ok then
		for _, name in names do
			if string.match(name, "%.go$") and not string.match(name, "_test%.go$") then
				table.insert(files, "cmd/topencode/" .. name)
			end
		end
	end
	ok, names = pcall(tern.fs.list, tern.plugin.dir .. "/internal")
	if ok then
		for _, pkg in names do
			local okPkg, pkgFiles = pcall(tern.fs.list, tern.plugin.dir .. "/internal/" .. pkg)
			if okPkg then
				for _, name in pkgFiles do
					if string.match(name, "%.go$") and not string.match(name, "_test%.go$") then
						table.insert(files, "internal/" .. pkg .. "/" .. name)
					end
				end
			end
		end
	end
	table.sort(files)
	for _, rel in files do
		local okRead, content = pcall(tern.fs.read, tern.plugin.dir .. "/" .. rel, 1024 * 1024)
		if okRead then
			table.insert(parts, rel .. "\0" .. content)
		end
	end
	return tern.sha256(table.concat(parts, "\0"))
end

local function shimPresent(): boolean
	return fileExistsSafe(SHIM)
end

local function installShim(done: () -> ())
	tern.fs.mkdir(SHIM_DIR)
	if IS_WINDOWS then
		local ok, content = pcall(tern.fs.read, COMPANION)
		if ok then
			tern.fs.write(SHIM, content)
		end
		done()
		return
	end
	tern.process.run({ "/bin/sh", "-c", "ln -sf " .. posixQuote(COMPANION) .. " " .. posixQuote(SHIM) }, {}, function(_res: ProcessResult) done() end)
end

local function shimSettled()
	shimReady = shimPresent()
	publish(if shimReady then "ready" else "error", if shimReady then "topencode ready" else "Shim link failed")
end

local function ensureBuild(force: boolean)
	if building or unloaded then
		return
	end
	building = true
	local function fail(text: string)
		building = false
		publish("error", text)
	end

	if not force and fileExistsSafe(COMPANION) then
		local okStamp, stamp = pcall(tern.fs.read, STAMP_FILE, 4096)
		if okStamp and stamp == sourceStamp() then
			building = false
			if shimPresent() then
				shimReady = true
				publish("ready", "topencode ready")
				return
			end
			installShim(shimSettled)
			return
		end
	end

	local goBin = locateGo()
	if goBin == nil then
		fail("Go toolchain not found (set TOPENCODE_GO_BIN)")
		return
	end
	publish("building", "Building topencode…")
	tern.fs.mkdir(BIN_DIR)
	local next = COMPANION .. ".next"
	local version = pluginVersion()
	tern.process.run({
		goBin, "build", "-trimpath",
		"-ldflags", "-X main.version=" .. version,
		"-o", next, "./cmd/topencode",
	}, { cwd = tern.plugin.dir, timeout_ms = 300000 }, function(res: ProcessResult)
		if unloaded then
			return
		end
		if res.status ~= 0 then
			local first = string.match(res.stderr or "", "[^\r\n]+") or "go build failed"
			fail("Build failed: " .. first)
			return
		end
		tern.process.run({ "/bin/sh", "-c", "mv -f " .. posixQuote(next) .. " " .. posixQuote(COMPANION) }, {}, function(mv: ProcessResult)
			if mv.status ~= 0 then
				fail("Install failed")
				return
			end
			local stamp = sourceStamp()
			pcall(tern.fs.write, STAMP_FILE, stamp)
			building = false
			installShim(shimSettled)
		end)
	end)
end

if not IS_IOS then
	tern.on("spawn", function(spec: SpawnSpec): SpawnSpec?
		spec.env["TOPENCODE_DATA_DIR"] = tern.plugin.data
		spec.env["TOPENCODE_BIN"] = COMPANION
		local real = cachedOpencodeBin
		if real ~= nil then
			spec.env["TOPENCODE_OPENCODE_BIN"] = real
		end
		local noShim = spec.env["TOPENCODE_NO_SHIM"] == "1" or tern.getenv("TOPENCODE_NO_SHIM") == "1"
		if not shimReady or noShim then
			return spec
		end
		local noAgent = spec.env["TOPENCODE_NO_AGENT"] == "1" or tern.getenv("TOPENCODE_NO_AGENT") == "1"
		if not noAgent and spec.args ~= nil and not IS_WINDOWS and isShell(spec.program) then
			for i = 1, #spec.args - 1 do
				if spec.args[i] == "-c" and spec.args[i + 1] == "omp" then
					spec.args[i + 1] = posixQuote(COMPANION) .. " --agent-block"
					break
				end
			end
		end
		local pathKey = if IS_WINDOWS then "Path" else "PATH"
		local basePath = ""
		for k, v in spec.env do
			if string.lower(k) == "path" then
				if basePath == "" then
					basePath = v
				end
				spec.env[k] = nil
			end
		end
		if basePath == "" then
			basePath = INHERITED_PATH
		end
		if basePath ~= "" then
			local already = false
			for _, entry in splitPath(basePath) do
				if entry == SHIM_DIR then
					already = true
				end
			end
			spec.env[pathKey] = if already then basePath else SHIM_DIR .. PATH_SEP .. basePath
		end
		return spec
	end)

	pcall(function()
		tern.on("reopen", function(ev: ReopenEvent): string?
			if IS_WINDOWS then
				return nil
			end
			local line = ev.line or ""
			local ours = string.find(line, SHIM_DIR, 1, true) ~= nil or string.find(line, COMPANION, 1, true) ~= nil
			if not ours then
				return nil
			end
			return posixQuote(COMPANION) .. " --agent-block"
		end)
	end)

	tern.on("unload", function()
		unloaded = true
	end)

	tern.timer(300, function()
		locateOpencode()
		ensureBuild(false)
	end)

	local function pollRebuild()
		if unloaded then
			return
		end
		local ok, rebuildAt = pcall(tern.kv.get, "rebuild_request")
		if ok and type(rebuildAt) == "number" and rebuildAt > 0 then
			pcall(tern.kv.set, "rebuild_request", 0)
			ensureBuild(true)
		end
		tern.timer(2000, pollRebuild)
	end
	tern.timer(2000, pollRebuild)
end
