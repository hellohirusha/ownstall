import { NavLink, useNavigate } from "react-router-dom";
import {
  Briefcase,
  Factory,
  LogOut,
  Mail,
  MessageSquare,
  Package,
  ReceiptText,
  Sparkles,
  Store,
} from "lucide-react";
import { Logo } from "./Logo";
import { ThemeToggle } from "./ThemeToggle";
import { StoreStatusBanner } from "./StoreStatusBanner";
import { clearSession, getSessionUser } from "../lib/session";

const linkClass = ({ isActive }: { isActive: boolean; }) =>
  `flex shrink-0 items-center justify-start gap-2 rounded-lg px-2 py-2 text-xs font-medium whitespace-nowrap transition-colors sm:gap-1.5 sm:px-2.5 sm:text-sm xl:px-3 ${isActive
    ? "bg-brand-600 text-white"
    : "text-ink-600 hover:text-ink-900 hover:bg-ink-100"
  }`;

const SECTIONS = [
  { to: "/admin/stall", icon: Store, label: "Stall" },
  { to: "/admin/products", icon: Package, label: "Products" },
  { to: "/admin/orders", icon: ReceiptText, label: "Orders" },
  { to: "/admin/notify", icon: Mail, label: "Notify" },
  { to: "/admin/reply", icon: MessageSquare, label: "Reply" },
  { to: "/admin/hire", icon: Briefcase, label: "Hire Me" },
  { to: "/admin/manufacturing", icon: Factory, label: "Production" },
  { to: "/admin/ai", icon: Sparkles, label: "AI" },
];

export function AdminNav() {
  const navigate = useNavigate();
  const user = getSessionUser("tenant");

  const handleSignOut = () => {
    clearSession("tenant");
    navigate("/login", { replace: true });
  };

  return (
    <>
      <header className="sticky top-0 z-10 bg-white border-b border-ink-200">
        <div className="mx-auto flex w-full flex-wrap items-center justify-between gap-x-4 gap-y-2 px-3 py-3 sm:px-4 lg:px-6">
          <div className="shrink-0">
            <Logo size={28} />
          </div>

          <nav className="order-3 grid w-full grid-cols-2 gap-1 sm:grid-cols-4 xl:order-none xl:flex xl:min-w-0 xl:flex-1 xl:flex-wrap xl:items-center xl:justify-center xl:gap-1">
            {SECTIONS.map(({ to, icon: Icon, label }) => (
              <NavLink key={to} to={to} className={linkClass}>
                <Icon size={16} />
                <span className="whitespace-nowrap text-xs leading-tight sm:text-sm">
                  {label}
                </span>
              </NavLink>
            ))}
          </nav>

          <div className="order-2 ml-auto flex shrink-0 items-center gap-2 xl:order-none xl:ml-0 xl:gap-3">
            {user?.email && (
              <span className="hidden whitespace-nowrap text-sm text-ink-500 xl:inline">
                {user.email}
              </span>
            )}
            <ThemeToggle />
            <button
              onClick={handleSignOut}
              aria-label="Sign out"
              className="flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg px-3 py-2
                         text-sm font-medium text-ink-600 transition-colors
                         hover:bg-ink-100 hover:text-ink-900"
            >
              <LogOut size={16} />
              <span className="hidden sm:inline">Sign out</span>
            </button>
          </div>
        </div>
      </header>
      <StoreStatusBanner />
    </>
  );
}
