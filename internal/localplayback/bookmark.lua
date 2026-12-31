-- The containing directory is private and unique to a listener and episode.
-- Only record observed playback, never the requested seek or wall time.
local script = debug.getinfo(1, "S").source:sub(2)
local dir = script:match("^(.*)/")
local bookmark = dir .. "/position"
local tmp = script .. ".tmp"
os.remove(script)
local loaded, ended, last = false, false, nil

local function checkpoint()
    if not loaded or ended or mp.get_property_bool("seeking") then return end
    local pos = mp.get_property_number("time-pos")
    local duration = mp.get_property_number("duration")
    if not pos or not duration or pos < 1 or pos >= duration then return end
    local data = string.format("%.0f %.0f\n", math.floor(pos * 1000), math.floor(duration * 1000))
    if data == last then return end
    local f = io.open(tmp, "w")
    if not f then return end
    local wrote = f:write(data)
    local closed = f:close()
    if wrote and closed and os.rename(tmp, bookmark) then last = data end
    os.remove(tmp)
end

mp.register_event("file-loaded", function()
    if loaded then ended = true end
    loaded = true
end)
mp.add_periodic_timer(1, checkpoint)
mp.register_event("end-file", function(e)
    if not ended and loaded and e.reason == "eof" then os.remove(bookmark) end
    ended = true
end)
mp.register_event("shutdown", checkpoint)
