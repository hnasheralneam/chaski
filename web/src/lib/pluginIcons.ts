import ExtensionIcon from '@mui/icons-material/ExtensionOutlined';
import ViewKanbanIcon from '@mui/icons-material/ViewKanbanOutlined';
import DashboardIcon from '@mui/icons-material/DashboardOutlined';
import CalendarIcon from '@mui/icons-material/CalendarMonthOutlined';
import MailIcon from '@mui/icons-material/MailOutline';
import NoteIcon from '@mui/icons-material/DescriptionOutlined';
import BookmarkIcon from '@mui/icons-material/BookmarkBorder';
import CodeIcon from '@mui/icons-material/Code';
import TerminalIcon from '@mui/icons-material/Terminal';
import StorageIcon from '@mui/icons-material/StorageOutlined';
import CloudIcon from '@mui/icons-material/CloudOutlined';
import TableIcon from '@mui/icons-material/TableChartOutlined';
import ChartIcon from '@mui/icons-material/Insights';
import ListIcon from '@mui/icons-material/Checklist';
import FolderIcon from '@mui/icons-material/FolderOutlined';
import GlobeIcon from '@mui/icons-material/Language';
import BoltIcon from '@mui/icons-material/Bolt';
import DesktopIcon from '@mui/icons-material/DesktopWindowsOutlined';
import TuneIcon from '@mui/icons-material/Tune';
import MovieIcon from '@mui/icons-material/MovieOutlined';
import ImageIcon from '@mui/icons-material/ImageOutlined';
import MusicIcon from '@mui/icons-material/MusicNote';
import PaletteIcon from '@mui/icons-material/PaletteOutlined';
import TextIcon from '@mui/icons-material/Notes';

const ICONS: Record<string, typeof ExtensionIcon> = {
  extension: ExtensionIcon,
  kanban: ViewKanbanIcon,
  board: ViewKanbanIcon,
  deck: ViewKanbanIcon,
  dashboard: DashboardIcon,
  calendar: CalendarIcon,
  mail: MailIcon,
  note: NoteIcon,
  description: NoteIcon,
  bookmark: BookmarkIcon,
  code: CodeIcon,
  terminal: TerminalIcon,
  storage: StorageIcon,
  cloud: CloudIcon,
  table: TableIcon,
  chart: ChartIcon,
  list: ListIcon,
  tasks: ListIcon,
  folder: FolderIcon,
  globe: GlobeIcon,
  web: GlobeIcon,
  bolt: BoltIcon,
  desktop: DesktopIcon,
  monitor: DesktopIcon,
  tune: TuneIcon,
  movie: MovieIcon,
  video: MovieIcon,
  image: ImageIcon,
  music: MusicIcon,
  palette: PaletteIcon,
  text: TextIcon,
};

export function pluginIcon(name?: string): typeof ExtensionIcon {
  return ICONS[(name ?? '').toLowerCase()] ?? ExtensionIcon;
}
