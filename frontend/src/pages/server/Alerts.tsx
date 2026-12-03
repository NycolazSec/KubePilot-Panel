import AlertsForm from '../../components/AlertsForm';
import { useServer } from './ServerLayout';

export default function Alerts() {
  const { server } = useServer();
  return <div className="max-w-3xl"><AlertsForm base={`/servers/${server.id}/alerts`} /></div>;
}
