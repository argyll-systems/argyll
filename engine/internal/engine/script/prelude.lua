-- a script reads a library table through its own environment but writes
-- straight to the shared one, so each is replaced by a read-only stand-in
for _, name in ipairs({"string", "table", "math", "bit32"}) do
  local real = _ENV[name]
  if real then
    _ENV[name] = setmetatable({}, {
      __index = real,
      __newindex = function() error(name .. " is read-only") end,
      __metatable = false,
    })
  end
end
