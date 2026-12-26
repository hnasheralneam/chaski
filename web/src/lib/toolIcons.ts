import AgentIcon from '@mui/icons-material/SmartToyOutlined';
import BrowserIcon from '@mui/icons-material/TravelExplore';
import ChecklistIcon from '@mui/icons-material/ChecklistOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import FileIcon from '@mui/icons-material/DescriptionOutlined';
import KeyIcon from '@mui/icons-material/KeyOutlined';
import QuestionIcon from '@mui/icons-material/HelpOutlineOutlined';
import ScheduleIcon from '@mui/icons-material/ScheduleOutlined';
import SearchIcon from '@mui/icons-material/Search';
import SessionIcon from '@mui/icons-material/ForumOutlined';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import TerminalIcon from '@mui/icons-material/TerminalOutlined';
import ToolIcon from '@mui/icons-material/BuildOutlined';
import WikiIcon from '@mui/icons-material/MenuBookOutlined';

/** The first match decides, so specific names come before general ones. */
const ICONS: [RegExp, typeof ToolIcon][] = [
  [/^(web_|browser)/, BrowserIcon],
  [/^wiki/, WikiIcon],
  [/session/, SessionIcon],
  [/agent/, AgentIcon],
  [/^(execute|job)/, TerminalIcon],
  [/^todo/, ChecklistIcon],
  [/^request_credential$/, KeyIcon],
  [/^question$/, QuestionIcon],
  [/^schedule/, ScheduleIcon],
  [/^settings$/, SettingsIcon],
  [/^(edit|write)$/, EditIcon],
  [/^read$/, FileIcon],
  [/search|grep|glob|find/, SearchIcon],
];

export const toolIcon = (name: string) => ICONS.find(([match]) => match.test(name))?.[1] ?? ToolIcon;
