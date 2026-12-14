// 预置官方 WebUI（MetaCubeXD）的默认后端地址：本机 mihomo external-controller。
// 这样无论从 http://127.0.0.1:9090/ui/（内核 external-ui）还是
// http://127.0.0.1:9092/（mihomo-webui 独立进程）打开，都不用再手填后端。
// 改过 CONTROLLER 端口时同步改这里。
window.__METACUBEXD_CONFIG__ = {
  defaultBackendURL: 'http://127.0.0.1:9090',
  githubToken: '',
}
