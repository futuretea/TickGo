import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import type { AgentIntegrationStatus, ConfigView } from "../../generated/mygo";
import { AICopilotModal, type AIClient } from "./AICopilotModal";
import type { AgentIntegrationClient } from "./AgentConnectTab";

function makeDisabledConfig(): ConfigView {
  return {
    enabled: false,
    preset: "openai",
    baseUrl: "https://api.openai.com/v1",
    model: "gpt-4o-mini",
    hasApiKey: false,
  };
}

function makeUnusedAIClient(): AIClient {
  return {
    saveConfig: mock(async () => makeDisabledConfig()),
    testConnection: mock(async () => ({ ok: true, model: "gpt-4o-mini", latencyMs: 10, message: "ok" })),
    listModels: mock(async () => []),
    proposeCapture: mock(async () => { throw new Error("unexpected"); }),
    proposeSchedule: mock(async () => { throw new Error("unexpected"); }),
    proposeBreakdown: mock(async () => { throw new Error("unexpected"); }),
    generateReview: mock(async () => { throw new Error("unexpected"); }),
    applyProposal: mock(async () => { throw new Error("unexpected"); }),
    undoBatch: mock(async () => { throw new Error("unexpected"); }),
    listRecentBatches: mock(async () => []),
  };
}

function makeDesktopStatus(overrides: Partial<AgentIntegrationStatus> = {}): AgentIntegrationStatus {
  const cli = "/Applications/TickGo.app/Contents/Resources/tickgo";
  return {
    supported: true,
    os: "darwin",
    cliAvailable: true,
    cliSource: "bundled",
    bundledCliPath: cli,
    canInstallLink: true,
    linkPath: "/Users/demo/.local/bin/tickgo",
    linkStatus: "missing",
    linkInPath: false,
    pathExportHint: 'export PATH="$HOME/.local/bin:$PATH"',
    mcpCommand: cli,
    mcpConfigJson: JSON.stringify({ mcpServers: { tickgo: { command: cli, args: ["mcp"] } } }, null, 2),
    mcpReadOnlyJson: JSON.stringify({ mcpServers: { "tickgo-readonly": { command: cli, args: ["mcp", "--read-only"] } } }, null, 2),
    skills: [
      { id: "agents", label: "通用 Agent (Codex / Antigravity)", displayPath: "~/.agents/skills/tickgo", path: "/Users/demo/.agents/skills/tickgo", status: "missing" },
      { id: "claude", label: "Claude Code", displayPath: "~/.claude/skills/tickgo", path: "/Users/demo/.claude/skills/tickgo", status: "symlink" },
      { id: "gemini", label: "Antigravity / Gemini", displayPath: "~/.gemini/config/skills/tickgo", path: "/Users/demo/.gemini/config/skills/tickgo", status: "outdated" },
    ],
    ...overrides,
  };
}

describe("AICopilotModal External Agent tab", () => {
  test("accessible even when embedded AI is disabled; supports CLI install, MCP copy, and Skill install", async () => {
    const initial = makeDesktopStatus();
    const afterCLI = makeDesktopStatus({ linkStatus: "installed" });
    const afterSkill = makeDesktopStatus({
      linkStatus: "installed",
      skills: initial.skills.map((s) => (s.id === "agents" ? { ...s, status: "installed" } : s)),
    });

    const integrationClient: AgentIntegrationClient = {
      agentIntegration: mock(async () => initial),
      installCLISymlink: mock(async () => afterCLI),
      installAgentSkill: mock(async () => afterSkill),
    };
    const copied: string[] = [];
    const copyText = mock(async (text: string) => {
      copied.push(text);
    });

    const view = render(
      <AICopilotModal
        open
        config={makeDisabledConfig()}
        lists={[]}
        tasks={[]}
        onClose={() => {}}
        onConfigChange={() => {}}
        client={makeUnusedAIClient()}
        integrationClient={integrationClient}
        copyText={copyText}
      />
    );

    fireEvent.click(view.getByRole("button", { name: "接入外部 Agent（CLI / MCP）" }));
    await waitFor(() => {
      expect(view.getByText(/应用已内置/)).toBeTruthy();
    });

    fireEvent.click(view.getByRole("button", { name: "安装 tickgo 命令" }));
    await waitFor(() => {
      expect(integrationClient.installCLISymlink).toHaveBeenCalledTimes(1);
      expect(view.getByText(/已将 tickgo 链接至/)).toBeTruthy();
      expect(view.getByRole("button", { name: "复制 PATH" })).toBeTruthy();
    });

    fireEvent.click(view.getByRole("button", { name: "只读" }));
    fireEvent.click(view.getByRole("button", { name: "复制 MCP 配置" }));
    await waitFor(() => {
      expect(copied.length).toBe(1);
      expect(copied[0]).toContain('"--read-only"');
      expect(copied[0]).toContain("/Applications/TickGo.app/Contents/Resources/tickgo");
    });

    expect((view.getByRole("button", { name: "已软链" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(view.getByRole("button", { name: "一键安装" }));
    await waitFor(() => {
      expect(integrationClient.installAgentSkill).toHaveBeenCalledWith("agents");
      expect(view.getByText(/已安装 TickGo Skill 到 ~\/\.agents\/skills\/tickgo/)).toBeTruthy();
    });
  });

  test("locks modal dismiss/tabs/onBusyChange during in-flight install and blocks same-tick double submit", async () => {
    const initial = makeDesktopStatus();
    const afterCLI = makeDesktopStatus({ linkStatus: "installed" });
    let resolveInstall!: (res: AgentIntegrationStatus) => void;
    const installCLISymlink = mock(
      () => new Promise<AgentIntegrationStatus>((resolve) => { resolveInstall = resolve; })
    );
    const integrationClient: AgentIntegrationClient = {
      agentIntegration: mock(async () => initial),
      installCLISymlink,
      installAgentSkill: mock(async () => afterCLI),
    };
    const onClose = mock(() => {});
    const busyEvents: boolean[] = [];

    const view = render(
      <AICopilotModal
        open
        initialTab="agents"
        config={makeDisabledConfig()}
        lists={[]}
        tasks={[]}
        onClose={onClose}
        onConfigChange={() => {}}
        onBusyChange={(b) => busyEvents.push(b)}
        client={makeUnusedAIClient()}
        integrationClient={integrationClient}
      />
    );

    await waitFor(() => {
      expect(view.getByRole("button", { name: "安装 tickgo 命令" })).toBeTruthy();
    });

    const installBtn = view.getByRole("button", { name: "安装 tickgo 命令" });
    // Two synchronous same-tick clicks must only issue one IPC call.
    fireEvent.click(installBtn);
    fireEvent.click(installBtn);
    expect(installCLISymlink).toHaveBeenCalledTimes(1);

    await waitFor(() => {
      expect(busyEvents[busyEvents.length - 1]).toBe(true);
      expect((view.getByRole("button", { name: "关闭 AI 助手" }) as HTMLButtonElement).disabled).toBe(true);
      expect((view.getByRole("tab", { name: "模型设置" }) as HTMLButtonElement).disabled).toBe(true);
    });

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(0);

    await act(async () => {
      resolveInstall(afterCLI);
    });

    await waitFor(() => {
      expect(busyEvents[busyEvents.length - 1]).toBe(false);
      expect((view.getByRole("button", { name: "关闭 AI 助手" }) as HTMLButtonElement).disabled).toBe(false);
    });
  });

  test("supports retry after initial load failure and adapts MCP copy when CLI is missing", async () => {
    let calls = 0;
    const missingCLI = makeDesktopStatus({
      cliAvailable: false,
      cliSource: "missing",
      bundledCliPath: "",
      mcpCommand: "tickgo",
      mcpConfigJson: JSON.stringify({ mcpServers: { tickgo: { command: "tickgo", args: ["mcp"] } } }, null, 2),
      mcpReadOnlyJson: JSON.stringify({ mcpServers: { "tickgo-readonly": { command: "tickgo", args: ["mcp", "--read-only"] } } }, null, 2),
    });
    const integrationClient: AgentIntegrationClient = {
      agentIntegration: mock(async () => {
        calls += 1;
        if (calls === 1) throw new Error("temporary failure");
        return missingCLI;
      }),
      installCLISymlink: mock(async () => missingCLI),
      installAgentSkill: mock(async () => missingCLI),
    };

    const view = render(
      <AICopilotModal
        open
        initialTab="agents"
        config={makeDisabledConfig()}
        lists={[]}
        tasks={[]}
        onClose={() => {}}
        onConfigChange={() => {}}
        client={makeUnusedAIClient()}
        integrationClient={integrationClient}
      />
    );

    await waitFor(() => {
      expect(view.getByRole("button", { name: "重试" })).toBeTruthy();
    });
    fireEvent.click(view.getByRole("button", { name: "重试" }));
    await waitFor(() => {
      expect(view.getByText(/当前未检测到本机 tickgo 二进制/)).toBeTruthy();
    });
  });

  test("shows desktop-only message on mobile platforms", async () => {
    const mobileStatus = makeDesktopStatus({ supported: false, os: "ios", skills: [] });
    const integrationClient: AgentIntegrationClient = {
      agentIntegration: mock(async () => mobileStatus),
      installCLISymlink: mock(async () => mobileStatus),
      installAgentSkill: mock(async () => mobileStatus),
    };

    const view = render(
      <AICopilotModal
        open
        initialTab="agents"
        config={makeDisabledConfig()}
        lists={[]}
        tasks={[]}
        onClose={() => {}}
        onConfigChange={() => {}}
        client={makeUnusedAIClient()}
        integrationClient={integrationClient}
      />
    );

    await waitFor(() => {
      expect(view.getByText(/仅支持桌面端/)).toBeTruthy();
    });
  });
});
