# openhands 参考结论（Wave 2）

- 快照与许可证见 `meta.json`，统计见 `inventory.csv`。
- 结论：OpenHands 的 Web 组件与服务拆分较细，Astra 以单体 Go 控制面 + worker 已覆盖会话、运行、轨迹、checkpoint 与容器抽象；只记录映射，不引入其前端/服务栈。
- 逐项映射见 `analysis.md`，差距见 `gap.md`。
