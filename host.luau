--!strict

local IS_IOS = tern.runtime.os == "ios"

local cachedOpencodeBin: string? = nil

local function fileExistsSafe(p: string): boolean
	if IS_IOS then
		return false
	end
	local ok, exists = pcall(tern.fs.exists, p)
	return ok and exists == true
end

local function locateOpencode(): string?
	if cachedOpencodeBin ~= nil then
		return cachedOpencodeBin
	end
	local override = tern.getenv("TOPENCODE_OPENCODE_BIN")
	if override ~= nil and override ~= "" and fileExistsSafe(override) then
		cachedOpencodeBin = override
		return override
	end
	local home = tern.getenv("HOME") or tern.getenv("USERPROFILE") or ""
	local dirs: { string } = {}
	for entry in string.gmatch(tern.getenv("PATH") or "", "[^:]+") do
		if string.sub(entry, 1, 1) == "/" then
			table.insert(dirs, entry)
		end
	end
	if home ~= "" then
		table.insert(dirs, home .. "/.local/bin")
		table.insert(dirs, home .. "/.opencode/bin")
		table.insert(dirs, home .. "/.cargo/bin")
	end
	for _, dir in ipairs(dirs) do
		local candidate = dir .. "/opencode"
		if fileExistsSafe(candidate) then
			cachedOpencodeBin = candidate
			return candidate
		end
	end
	return nil
end

if not IS_IOS then
	tern.on("spawn", function(spec: SpawnSpec): SpawnSpec?
		if spec.env["TOPENCODE_NO_SHIM"] == "1" then
			return nil
		end
		spec.env["TOPENCODE_DATA_DIR"] = tern.plugin.data
		spec.env["TOPENCODE_BIN"] = tern.plugin.data .. "/bin/topencode"
		local bin = locateOpencode()
		if bin ~= nil then
			spec.env["TOPENCODE_OPENCODE_BIN"] = bin
		end
		return spec
	end)
end
