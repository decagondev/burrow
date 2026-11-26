-- init.lua - the user's own Neovim config in make nvim-smoke (W34-S04):
-- the smoke copies it to ~/.config/nvim/init.lua, so nvim reads it at
-- every start. It adds :Burrow, which appends a line saying which terminal
-- nvim draws on; the smoke types it on the console and in st and checks
-- the saved files. It must never write anything itself: only buffers.
-- Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S04).
vim.o.swapfile = true
vim.api.nvim_create_user_command('Burrow', function()
  local n = vim.api.nvim_buf_line_count(0)
  vim.api.nvim_buf_set_lines(0, n, n, false, { 'added by :Burrow on ' .. (vim.env.TERM or '?') })
end, { desc = 'append a line naming the terminal (nvim-smoke)' })
