import { Moon, Sun } from "lucide-react";
import { useTheme } from "../lib/theme";

export function ThemeToggle({ variant = "default" }: {
  variant?: "default" | "inverse";
}) {
  const { theme, toggleTheme } = useTheme();
  const nextTheme = theme === "light" ? "dark" : "light";
  const colorClasses = variant === "inverse"
    ? "border-white/25 text-white hover:bg-white/10 hover:text-white"
    : "border-ink-200 text-ink-600 hover:bg-ink-50 hover:text-ink-900";

  return (
    <button
      type="button"
      aria-label={`Switch to ${nextTheme} theme`}
      aria-pressed={theme === "dark"}
      title={`Switch to ${nextTheme} theme`}
      onClick={toggleTheme}
      data-theme-toggle={theme}
      className={`inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-full
                  theme-toggle border transition-colors ${colorClasses}`}
    >
      {theme === "light" ? <Moon size={18} /> : <Sun size={18} />}
    </button>
  );
}
