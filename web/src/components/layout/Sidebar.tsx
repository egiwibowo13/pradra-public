import { NavLink } from 'react-router-dom'
import { useScopedPermission, type PermissionRequirement } from '../../features/rbac/usePermission'
import { Logo } from '../Logo'
import {
  Activity,
  BookOpen,
  Boxes,
  Brain,
  Cpu,
  CreditCard,
  Database,
  DollarSign,
  FlaskConical,
  KeyRound,
  Layers,
  LayoutDashboard,
  Library,
  MessageSquare,
  Plug,
  Puzzle,
  Rocket,
  Settings,
  ShieldCheck,
  Sparkles,
  Users,
  Wand2,
  Workflow,
  Wrench,
  type LucideIcon,
} from 'lucide-react'

interface NavItem {
  to: string
  label: string
  icon: LucideIcon
  end?: boolean
  // Permission the item is gated on. Undefined = visible to any authenticated
  // user. The matching route is guarded by <RequirePermission> too — hiding the
  // link alone would still leave the page deep-linkable.
  requires?: PermissionRequirement
}

// Nav grouped by lifecycle stage so long lists stay scannable — a quiet
// normal-case label heads each group (Linear-style).
const groups: { label?: string; items: NavItem[] }[] = [
  {
    items: [{ to: '/dashboard', label: 'Dashboard', icon: LayoutDashboard, end: true }],
  },
  {
    label: 'Generative AI',
    items: [
      { to: '/ai-studio', label: 'AI Studio', icon: Sparkles },
      // Generative AI, not Automation: a user starts from "I want to talk to a
      // capability", and an agent just happens to be one of the types that can
      // hold a conversation.
      { to: '/chat', label: 'Chat', icon: MessageSquare },
      { to: '/knowledge', label: 'Knowledge sources', icon: Library },
      { to: '/finetune', label: 'Fine-tuning', icon: Wand2 },
    ],
  },
  {
    label: 'Machine Learning',
    items: [
      { to: '/solutions', label: 'Solutions', icon: Boxes },
      { to: '/datasets', label: 'Datasets', icon: Database },
      { to: '/connectors', label: 'Connectors', icon: Plug },
      { to: '/training', label: 'Training', icon: FlaskConical },
      { to: '/models', label: 'Models', icon: Brain },
    ],
  },
  {
    label: 'Operations',
    items: [
      { to: '/deployments', label: 'Deployments', icon: Rocket },
      { to: '/batch-predictions', label: 'Batch predictions', icon: Layers },
      { to: '/monitoring', label: 'Monitoring', icon: Activity },
      { to: '/budgets', label: 'Budgets', icon: DollarSign },
    ],
  },
  {
    label: 'Automation',
    items: [
      { to: '/workflows', label: 'Workflows', icon: Workflow },
      { to: '/agent-tools', label: 'Agent tools', icon: Wrench },
      {
        to: '/tool-workers',
        label: 'Tool workers',
        icon: Cpu,
        // Org-scoped registry like /secrets: org_admin and platform_admin
        // manage it. Hiding the link is convenience — the server refuses.
        requires: { action: 'manage', resource: 'tool_worker', scope: 'org' },
      },
      { to: '/agent-approvals', label: 'Agent approvals', icon: ShieldCheck },
    ],
  },
  {
    label: 'System',
    items: [
      { to: '/docs', label: 'Documentation', icon: BookOpen },
      // Both are org-scoped registries: org_admin and platform_admin manage
      // them, a workspace_member/viewer holds neither grant.
      {
        to: '/secrets',
        label: 'Secrets',
        icon: KeyRound,
        requires: { action: 'manage', resource: 'secrets', scope: 'org' },
      },
      {
        to: '/plugins',
        label: 'Plugins',
        icon: Puzzle,
        requires: { action: 'manage', resource: 'plugin', scope: 'org' },
      },
      {
        to: '/plans',
        label: 'Subscription plans',
        icon: CreditCard,
        // Platform-level catalog (P-190): platform_admin only, deliberately not
        // granted to org_admin. The catalog is never exposed to org users.
        requires: { action: 'manage', resource: 'subscription_plan' },
      },
      {
        to: '/administration/users',
        label: 'Users',
        icon: Users,
        // GET /users is gated on read:user with a nil scope resolver, so only a
        // platform-scoped grant satisfies it: org_admin holds read:user at
        // organization scope and is still denied. Platform_admin only.
        requires: { action: 'read', resource: 'user' },
      },
      { to: '/administration', label: 'Administration', icon: Settings, end: true },
    ],
  },
]

function NavItemLink({ item }: { item: NavItem }) {
  const Icon = item.icon
  return (
    <NavLink
      to={item.to}
      end={item.end}
      className={({ isActive }) =>
        `group flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-[13px] transition-colors ${
          isActive
            ? 'bg-sidebar-accent text-foreground font-medium'
            : 'text-sidebar-foreground hover:bg-sidebar-accent/60 hover:text-foreground'
        }`
      }
    >
      <Icon
        className="text-muted-foreground group-hover:text-foreground size-4 shrink-0 transition-colors"
        strokeWidth={1.75}
        aria-hidden
      />
      <span className="truncate">{item.label}</span>
    </NavLink>
  )
}

// A permission-gated entry is rendered by its own component so the hook call
// stays unconditional; it stays hidden while the check is in flight, so a user
// without the permission never sees the link appear and then vanish.
function GatedNavItem({ item }: { item: NavItem }) {
  const { data: allowed } = useScopedPermission(item.requires!)
  if (allowed !== true) return null
  return <NavItemLink item={item} />
}

export function Sidebar() {
  return (
    <aside className="bg-sidebar border-sidebar-border flex w-56 shrink-0 flex-col border-r">
      <nav aria-label="Primary" className="flex-1 overflow-y-auto px-3 py-3">
        {groups.map((group, i) => (
          <div key={group.label ?? i} className={i > 0 ? 'mt-4' : ''}>
            {group.label ? (
              <p className="text-muted-foreground/80 px-2.5 pb-1 text-[11px] font-medium">
                {group.label}
              </p>
            ) : null}
            <div className="flex flex-col gap-px">
              {group.items.map((item) =>
                item.requires ? (
                  <GatedNavItem key={item.to} item={item} />
                ) : (
                  <NavItemLink key={item.to} item={item} />
                ),
              )}
            </div>
          </div>
        ))}
      </nav>
      <footer className="border-sidebar-border text-muted-foreground border-t px-4 py-3 text-xs">
        <div className="flex items-center gap-2">
          <Logo variant="icon" className="h-4 w-4" alt="" />
          Pradra Studio · v0.1.0
        </div>
        <NavLink to="/terms" className="hover:text-foreground mt-2 inline-block transition-colors">
          Terms and Conditions
        </NavLink>
      </footer>
    </aside>
  )
}
