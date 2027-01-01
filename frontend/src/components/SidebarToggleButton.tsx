import { MenuIcon, PanelLeftIcon } from "./Icons";

export function SidebarToggleButton({
  onOpenMobileDrawer,
  desktopSidebarCollapsed = false,
  onExpandDesktopSidebar,
}: {
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
}) {
  return (
    <>
      <button
        type="button"
        onClick={onOpenMobileDrawer}
        aria-label="打开侧边栏"
        className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg md:hidden"
      >
        <MenuIcon className="h-5 w-5" />
      </button>
      {desktopSidebarCollapsed && onExpandDesktopSidebar && (
        <button
          type="button"
          onClick={onExpandDesktopSidebar}
          aria-label="展开侧边栏"
          title="展开侧边栏 (⌘\)"
          className="tg-btn-ghost hidden h-9 w-9 shrink-0 items-center justify-center rounded-lg text-[var(--text-secondary)] md:flex"
        >
          <PanelLeftIcon className="h-4 w-4" />
        </button>
      )}
    </>
  );
}
