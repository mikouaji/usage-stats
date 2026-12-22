# Blood's `ui` library

`pkg/ui` and `pkg/abi` are copied from [anomalyco/blood](https://github.com/anomalyco/blood) v0.0.19
(commit `2d107f1`, MIT, see `LICENSE`), without the tests and the macOS and Windows hosts.

They are a copy instead of a `.Blood` dependency for two reasons:

- `ui` doesn't compile on Linux as a dependency
  ([blood#229](https://github.com/anomalyco/blood/issues/229)). Workspace packages aren't affected.
- Its Linux host lacks things this app needs. The changes are marked `usage-stats patch`:
  - moving a frameless window (`blood_ui_start_move`), and resizing it at its edges
  - mouse cursors
  - waking for a file descriptor (`blood_ui_watch_fd`). Without it `Shell.fd` polls every 4 ms.
  - the box of a drawn node (`Runner.rect_of`), so the window can follow its content's height
  - OpenGL instead of Vulkan on Wayland, which takes about 55 MB of GPU memory instead of 210 MB
  - the point where the pointer enters or leaves the window
  - wgpu-native linked from `pkg/ui/linux/lib` into the binary, not loaded from `/usr/local/lib`

`tools/fetch-wgpu.sh` downloads wgpu-native, which isn't in git.
