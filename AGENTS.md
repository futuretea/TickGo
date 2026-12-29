# AGENTS.md

## Repo Contract

本仓库采用 [CONTRACT.md](CONTRACT.md) / [REVIEW.md](REVIEW.md) 规范性契约：

- **改代码前**：从仓库根到当前包逐层读 [REVIEW.md](REVIEW.md)（近的覆盖远的，命中的 skill 接线按强制引用加载）。
- **设计敏感或触及原语边界前**：再逐层读 [CONTRACT.md](CONTRACT.md)（先看既有原语与唯一闸口，不得绕过）。
- **变更架构边界或原语时**：必须在同一次改动内同步更新受影响的 [CONTRACT.md](CONTRACT.md)（维护约定见 `repo-contract` skill）。
- **代码审查时**：从仓库根逐层读 [REVIEW.md](REVIEW.md)（审查 pass 与严重级校准即本仓库 review 标准），涉及边界/原语时对照 [CONTRACT.md](CONTRACT.md)。
