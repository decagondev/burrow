-- census.lua - W34-S03: what Neovim does on a system, in one headless run:
-- buffers written and read back, swap, undo and shada files, libuv's timers
-- and file calls, a job and vim.system, :terminal on a pseudo-terminal,
-- tree-sitter parsers (shared objects nvim dlopens), msgpack-RPC over a Unix
-- socket, LuaJIT's compiler. Each check prints one "nv: ..." line the same
-- on any system (no times, no pids), so the host's run and Burrow's compare.
-- It must never touch files outside the work directory it is given.
-- Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S03, S04).
--
-- Usage: nvim --headless --clean -c 'luafile census.lua' -- <work-dir>
--   (or NVIM_CENSUS_WORK=<work-dir>)
local uv = vim.uv
local work = vim.env.NVIM_CENSUS_WORK or arg and arg[1]
assert(work and work ~= '', 'census.lua: no work directory')
local failed = 0

local function say(s) io.stdout:write('nv: ' .. s .. '\n') end
local function check(name, ok, detail)
  if ok then say(name .. ' ok') else failed = failed + 1; say(name .. ' FAIL ' .. tostring(detail)) end
end
local function readfile(p)
  local f = io.open(p, 'rb'); if not f then return nil end
  local s = f:read('*a'); f:close(); return s
end

vim.fn.mkdir(work .. '/swap', 'p')
vim.fn.mkdir(work .. '/undo', 'p')
local v = vim.version()
say(('version %d.%d.%d'):format(v.major, v.minor, v.patch))
say('jit ' .. (jit and jit.status() and 'on' or 'off'))

-- A buffer edited, its swap file present, written, read back; an undo file.
vim.o.directory = work .. '/swap//'
vim.o.undodir = work .. '/undo//'
vim.o.undofile = true
vim.cmd.edit(vim.fn.fnameescape(work .. '/a.txt'))
vim.api.nvim_buf_set_lines(0, 0, -1, false, { 'one', 'two', 'three' })
local swaps = vim.fn.glob(work .. '/swap/*', false, true)
check('swap file', #swaps == 1, #swaps)
vim.cmd("silent write")
check('write', readfile(work .. '/a.txt') == 'one\ntwo\nthree\n', readfile(work .. '/a.txt'))
check('undo file', #vim.fn.glob(work .. '/undo/*', false, true) == 1)
vim.cmd('normal! ggdd')
vim.cmd("silent write")
vim.cmd.bwipeout()
vim.cmd.edit(vim.fn.fnameescape(work .. '/a.txt'))
vim.cmd("silent undo")
check('undo after reopen', vim.api.nvim_buf_get_lines(0, 0, -1, false)[1] == 'one')
vim.cmd('bwipeout!')

-- Files through libuv and vim.fn.
local p = work .. '/dir/b.txt'
vim.fn.mkdir(work .. '/dir', 'p')
vim.fn.writefile({ 'bee' }, p)
check('uv stat', uv.fs_stat(p).size == 4)
check('rename', vim.fn.rename(p, work .. '/dir/c.txt') == 0 and uv.fs_stat(p) == nil)
check('readdir', vim.deep_equal(vim.fn.readdir(work .. '/dir'), { 'c.txt' }))
check('delete', vim.fn.delete(work .. '/dir', 'rf') == 0)

-- A timer, a job, vim.system.
local fired = false
local t = uv.new_timer()
t:start(20, 0, function() fired = true end)
check('timer', vim.wait(2000, function() return fired end))
t:close()
local out = {}
local job = vim.fn.jobstart({ 'sh', '-c', 'echo job-out; exit 3' }, {
  on_stdout = function(_, d) vim.list_extend(out, d) end,
})
check('job exit', vim.fn.jobwait({ job }, 5000)[1] == 3)
check('job output', out[1] == 'job-out', out[1])
local r = vim.system({ 'sh', '-c', 'echo sys-out' }, { text = true }):wait()
check('vim.system', r.code == 0 and r.stdout == 'sys-out\n', r.stdout)

-- :terminal: a shell on a pseudo-terminal, its output in the buffer.
vim.cmd.enew()
local tj = vim.fn.jobstart({ 'sh', '-c', 'echo term-$((40+2)); stty size' }, { term = true })
local seen = vim.wait(5000, function()
  return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), '\n'):find('term%-42') ~= nil
end)
check('terminal', tj > 0 and seen)
vim.fn.jobwait({ tj }, 5000)
vim.cmd('bwipeout!')

-- Tree-sitter: the bundled parsers, loaded from lib/nvim/parser.
for _, lang in ipairs({ 'lua', 'c', 'vim' }) do
  local src = ({ lua = 'local x = 1', c = 'int x = 1;', vim = 'let x = 1' })[lang]
  local ok, tree = pcall(function() return vim.treesitter.get_string_parser(src, lang):parse()[1] end)
  check('treesitter ' .. lang, ok and tree:root():child_count() > 0, tree)
end

-- msgpack-RPC to this nvim over a Unix socket.
local addr = vim.fn.serverstart(work .. '/nvim.sock')
local chan = vim.fn.sockconnect('pipe', addr, { rpc = true })
check('rpc', chan > 0 and vim.rpcrequest(chan, 'nvim_eval', '6*7') == 42)
vim.fn.chanclose(chan)
vim.fn.serverstop(addr)
check('mpack', vim.deep_equal(vim.mpack.decode(vim.mpack.encode({ 1, 'two', { three = 3 } })), { 1, 'two', { three = 3 } }))

-- LuaJIT compiling a hot loop, and a shada file.
local sum = 0
for i = 1, 3000000 do sum = sum + i % 7 end
check('jit loop', sum == 8999997, sum)
vim.cmd.wshada(vim.fn.fnameescape(work .. '/shada'))
check('shada', (uv.fs_stat(work .. '/shada') or {}).size ~= nil)

say(failed == 0 and 'census done' or ('census FAILED ' .. failed))
vim.cmd(failed == 0 and 'qa!' or 'cq!')
