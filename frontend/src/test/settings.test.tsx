import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import type { AgentIntegrationStatus, AppInfo, ConfigView, List } from "../generated/mygo";
import { AICopilotModal } from "../features/ai/AICopilotModal";
import { CalendarView } from "../features/calendar/CalendarView";
import { PomodoroView } from "../features/pomodoro/PomodoroView";
import { Sidebar } from "../features/sidebar/Sidebar";
import type { AgentIntegrationClient } from "../features/ai/AgentConnectTab";
import { shouldHandleSidebarShortcut } from "../hooks/useDesktopSidebar";
import { SettingsModal } from "../SettingsModal";

const baseAIConfig: ConfigView = {
  enabled: false,
  preset: "openai",
  baseUrl: "https://api.openai.com/v1",
  model: "gpt-4o-mini",
  hasApiKey: false,
};

const sampleAppInfo: AppInfo = {
  name: "TickGo",
  version: "0.1.1",
  os: "darwin",
  arch: "arm64",
  goVersion: "go1.27.5",
  deviceId: "dev-1",
  dbPath: "/tmp/tickgo/tickgo.db",
  schemaVersion: 4,
  stats: { listsCount: 1, tasksCount: 0, pendingOutbox: 0 },
};

function makeDesktopIntegrationStatus(): AgentIntegrationStatus {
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
    skills: [],
  };
}

describe("SettingsModal & contextual AI entry points", () => {
  test("SettingsModal switches across all 4 tabs and locks close/Escape/tabs while an operation is busy", async () => {
    const initial = makeDesktopIntegrationStatus();
    const afterCLI = { ...initial, linkStatus: "installed" };
    let resolveInstall!: (res: AgentIntegrationStatus) => void;
    const integrationClient: AgentIntegrationClient = {
      agentIntegration: mock(async () => initial),
      installCLISymlink: mock(() => new Promise<AgentIntegrationStatus>((r) => { resolveInstall = r; })),
      installAgentSkill: mock(async () => afterCLI),
    };
    const onClose = mock(() => {});

    const view = render(
      <SettingsModal
        open={true}
        initialTab="sync"
        appInfo={sampleAppInfo}
        syncStatus={{
          loggedIn: false,
          serverUrl: "https://sync.example.com",
          userEmail: "",
          state: "idle",
          pendingCount: 0,
          lastSyncAtMs: 0,
          insecureHttpWarning: false,
        }}
        aiConfig={baseAIConfig}
        onClose={onClose}
        onSyncLogin={async () => {}}
        onSyncRegister={async () => {}}
        onSyncNow={async () => {}}
        onSyncLogout={async () => {}}
        onAIConfigChange={() => {}}
        onBackupImported={() => {}}
        integrationClient={integrationClient}
      />
    );

    expect(view.getByRole("tab", { name: "云同步" }).getAttribute("aria-selected")).toBe("true");
    // WAI-ARIA keyboard navigation on Settings tablist
    const tablist = view.getByRole("tablist", { name: "设置分类" });
    fireEvent.keyDown(tablist, { key: "ArrowDown" });
    expect(view.getByRole("tab", { name: "AI 模型" }).getAttribute("aria-selected")).toBe("true");
    expect(view.getByLabelText("接口 Base URL")).toBeTruthy();
    fireEvent.keyDown(tablist, { key: "End" });
    expect(view.getByRole("tab", { name: "本地备份" }).getAttribute("aria-selected")).toBe("true");
    expect(view.getByRole("button", { name: "导出 JSON 备份" })).toBeTruthy();
    fireEvent.click(view.getByRole("tab", { name: "外部 Agent" }));

    await waitFor(() => expect(view.getByRole("button", { name: "安装 tickgo 命令" })).toBeTruthy());
    expect(integrationClient.agentIntegration).toHaveBeenCalledTimes(1);
    fireEvent.click(view.getByRole("button", { name: "安装 tickgo 命令" }));

    await waitFor(() => {
      expect((view.getByRole("button", { name: "关闭设置" }) as HTMLButtonElement).disabled).toBe(true);
      expect((view.getByRole("tab", { name: "AI 模型" }) as HTMLButtonElement).disabled).toBe(true);
      expect((view.getByRole("tab", { name: "云同步" }) as HTMLButtonElement).disabled).toBe(true);
    });

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(0);

    await act(async () => {
      resolveInstall(afterCLI);
    });
    await waitFor(() => {
      expect((view.getByRole("button", { name: "关闭设置" }) as HTMLButtonElement).disabled).toBe(false);
    });

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);

    // Reopening directly on "ai" after closing from "agents" must NOT flash "agents" or call agentIntegration() again
    view.rerender(
      <SettingsModal
        open={false}
        initialTab="agents"
        appInfo={sampleAppInfo}
        syncStatus={{
          loggedIn: false,
          serverUrl: "https://sync.example.com",
          userEmail: "",
          state: "idle",
          pendingCount: 0,
          lastSyncAtMs: 0,
          insecureHttpWarning: false,
        }}
        aiConfig={baseAIConfig}
        onClose={onClose}
        onSyncLogin={async () => {}}
        onSyncRegister={async () => {}}
        onSyncNow={async () => {}}
        onSyncLogout={async () => {}}
        onAIConfigChange={() => {}}
        onBackupImported={() => {}}
        integrationClient={integrationClient}
      />
    );
    view.rerender(
      <SettingsModal
        open={true}
        initialTab="ai"
        appInfo={sampleAppInfo}
        syncStatus={{
          loggedIn: false,
          serverUrl: "https://sync.example.com",
          userEmail: "",
          state: "idle",
          pendingCount: 0,
          lastSyncAtMs: 0,
          insecureHttpWarning: false,
        }}
        aiConfig={baseAIConfig}
        onClose={onClose}
        onSyncLogin={async () => {}}
        onSyncRegister={async () => {}}
        onSyncNow={async () => {}}
        onSyncLogout={async () => {}}
        onAIConfigChange={() => {}}
        onBackupImported={() => {}}
        integrationClient={integrationClient}
      />
    );
    expect(view.getByRole("tab", { name: "AI 模型" }).getAttribute("aria-selected")).toBe("true");
    expect(integrationClient.agentIntegration).toHaveBeenCalledTimes(1);
  });

  test("CalendarView passes active list filter to AI 排期 and PomodoroView triggers AI 复盘", () => {
    const lists: List[] = [
      { id: "list-work", name: "工作", color: "#1f5fe0", sortOrder: 1, archived: false, updatedAtMs: 1, updatedByDevice: "d", serverSeq: 0 },
    ];
    const scheduleCalls: Array<string | undefined> = [];
    const cal = render(
      <CalendarView
        tasks={[]}
        lists={lists}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={async () => true}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
        aiEnabled={true}
        onOpenAISchedule={(listId) => scheduleCalls.push(listId)}
      />
    );

    fireEvent.click(cal.getByRole("button", { name: "AI 排期" }));
    fireEvent.change(cal.getByLabelText("按清单筛选日历"), { target: { value: "list-work" } });
    fireEvent.click(cal.getByRole("button", { name: "AI 排期" }));
    expect(scheduleCalls).toEqual([undefined, "list-work"]);
    cal.unmount();

    const onReview = mock(() => {});
    const pomo = render(
      <PomodoroView
        snapshot={null}
        stats={null}
        tasks={[]}
        syncStatus={null}
        onStartFocus={async () => {}}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={async () => {}}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
        aiEnabled={true}
        onOpenAIReview={onReview}
      />
    );
    fireEvent.click(pomo.getByRole("button", { name: "AI 复盘" }));
    expect(onReview).toHaveBeenCalledTimes(1);
  });

  test("hides desktop-only External Agent tab and AI onboarding action on mobile OS (iOS/Android)", () => {
    const iosInfo: AppInfo = { ...sampleAppInfo, os: "ios" };
    const view = render(
      <SettingsModal
        open={true}
        initialTab="agents"
        appInfo={iosInfo}
        syncStatus={null}
        aiConfig={baseAIConfig}
        onClose={() => {}}
        onSyncLogin={async () => {}}
        onSyncRegister={async () => {}}
        onSyncNow={async () => {}}
        onSyncLogout={async () => {}}
        onAIConfigChange={() => {}}
        onBackupImported={() => {}}
      />
    );
    const tabs = view.getAllByRole("tab");
    expect(tabs.map((t) => t.textContent)).toEqual(["云同步", "AI 模型", "本地备份"]);
    expect(view.queryByRole("tab", { name: "外部 Agent" })).toBeNull();
    expect(view.getByRole("tab", { name: "云同步" }).getAttribute("aria-selected")).toBe("true");
    view.unmount();

    const noopAIClient = {
      saveConfig: async () => baseAIConfig,
      testConnection: async () => ({ ok: true, model: "", latencyMs: 0, message: "" }),
      listModels: async () => [],
      listRecentBatches: async () => [],
      proposeCapture: async () => { throw new Error("unused"); },
      proposeSchedule: async () => { throw new Error("unused"); },
      proposeBreakdown: async () => { throw new Error("unused"); },
      generateReview: async () => { throw new Error("unused"); },
      applyProposal: async () => { throw new Error("unused"); },
      undoBatch: async () => { throw new Error("unused"); },
    };
    const aiView = render(
      <AICopilotModal
        open={true}
        layout="overlay"
        config={baseAIConfig}
        lists={[]}
        tasks={[]}
        allowExternalAgents={false}
        client={noopAIClient}
        onClose={() => {}}
        onOpenSettings={() => {}}
      />
    );
    expect(aiView.getByRole("button", { name: "配置 AI 模型" })).toBeTruthy();
    expect(aiView.queryByRole("button", { name: /接入外部 Agent/ })).toBeNull();
    aiView.unmount();
  });

  test("Sidebar footer removes redundant backup row/duplicate sync button and supports desktop collapse shortcut guards", () => {
    const onCollapse = mock(() => {});
    const onOpenBackup = mock(() => {});
    const onOpenSettings = mock(() => {});
    const sidebar = render(
      <Sidebar
        navMode={{ kind: "tasks", view: "today" }}
        onSelectNav={() => {}}
        searchQuery=""
        onSearchChange={() => {}}
        counts={null}
        lists={[]}
        tags={[]}
        pomodoro={null}
        syncStatus={null}
        onOpenSync={onOpenSettings}
        onOpenBackup={onOpenBackup}
        onOpenSettings={onOpenSettings}
        aiEnabled={false}
        aiOpen={false}
        onOpenAI={() => {}}
        onCreateList={async () => true}
        onUpdateList={async () => true}
        onRequestDeleteList={() => {}}
        onCreateTag={async () => undefined}
        onUpdateTag={async () => true}
        onRequestDeleteTag={() => {}}
        onCollapseDesktop={onCollapse}
      />
    );

    expect(sidebar.queryByRole("button", { name: /本地备份/ })).toBeNull();
    expect(sidebar.queryByRole("button", { name: "打开设置" })).toBeNull();
    fireEvent.click(sidebar.getByRole("button", { name: "自建云同步" }));
    expect(onOpenSettings).toHaveBeenCalledTimes(1);
    fireEvent.click(sidebar.getByRole("button", { name: "本地" }));
    expect(onOpenBackup).toHaveBeenCalledTimes(1);
    fireEvent.click(sidebar.getByRole("button", { name: "收起侧边栏" }));
    expect(onCollapse).toHaveBeenCalledTimes(1);
    sidebar.unmount();

    const baseEvt = { metaKey: true, ctrlKey: false, shiftKey: false, altKey: false, key: "\\", isComposing: false, keyCode: 220, target: null };
    expect(shouldHandleSidebarShortcut(baseEvt, false)).toBe(true);
    expect(shouldHandleSidebarShortcut(baseEvt, true)).toBe(false);
    expect(shouldHandleSidebarShortcut({ ...baseEvt, isComposing: true }, false)).toBe(false);
    const inputEl = document.createElement("input");
    expect(shouldHandleSidebarShortcut({ ...baseEvt, target: inputEl }, false)).toBe(false);
  });
});
