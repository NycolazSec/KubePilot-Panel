import { Activity, Boxes, Gauge, Layers, Network, Settings, Shield, Users } from 'lucide-react';
import { Outlet, useLocation } from 'react-router-dom';
import { PageHeader } from '../../components/ui';
import { t } from '../../i18n';

const sections: Record<string, [string, string, typeof Gauge]> = {
  '': [t('nav.overview'), t('admin.overviewHint'), Gauge],
  servers: [t('nav.servers'), t('admin.serversHint'), Boxes],
  users: [t('nav.users'), t('admin.usersHint'), Users],
  templates: [t('nav.templates'), t('admin.templatesHint'), Layers],
  settings: [t('nav.settings'), t('admin.settingsHint'), Settings],
  nodes: [t('nav.nodes'), t('admin.nodesHint'), Network],
  firewall: [t('nav.firewall'), t('admin.firewallHint'), Shield],
  activity: [t('nav.activity'), t('admin.activityHint'), Activity],
};

export default function AdminLayout() {
  const key = useLocation().pathname.replace(/^\/admin\/?/, '').split('/')[0];
  const [title, subtitle, Icon] = sections[key] || sections[''];
  return (
    <>
      <PageHeader icon={<Icon />} title={title} subtitle={subtitle} />
      <Outlet />
    </>
  );
}
