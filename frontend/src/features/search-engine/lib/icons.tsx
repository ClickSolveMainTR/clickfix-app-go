import {
  Activity,
  Bell,
  BookOpen,
  Building2,
  Contact,
  Download,
  FolderKanban,
  Inbox,
  MessageSquareText,
  StickyNote,
  HardDrive,
  KeyRound,
  LayoutDashboard,
  ScrollText,
  Settings2,
  Shield,
  SquareCheck,
  Upload,
  Users,
  type LucideIcon,
} from "lucide-react";

import { brandNavIcon } from "@/components/brand-logos";

const ICONS: Record<string, LucideIcon> = {
  users: Users,
  shield: Shield,
  pages: LayoutDashboard,
  bell: Bell,
  activity: Activity,
  logs: ScrollText,
  storage: HardDrive,
  access: KeyRound,
  imports: Upload,
  exports: Download,
  settings: Settings2,
  home: LayoutDashboard,
  github: brandNavIcon("github"),
  // Organization records (CF-45).
  inbox: Inbox,
  message: MessageSquareText,
  note: StickyNote,
  contact: Contact,
  building: Building2,
  conversations: Inbox,
  messages: MessageSquareText,
  contacts: Contact,
  companies: Building2,
  // Work management records (TMS-77).
  folder: FolderKanban,
  check: SquareCheck,
  book: BookOpen,
  work_projects: FolderKanban,
  work_tasks: SquareCheck,
  work_requests: Inbox,
  work_pages: BookOpen,
  work_notes: StickyNote,
  work_messages: MessageSquareText,
};

export function resolveSearchIcon(name?: string): LucideIcon {
  if (!name) return LayoutDashboard;
  return ICONS[name.toLowerCase()] ?? LayoutDashboard;
}
