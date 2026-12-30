// The networks this machine is on, and which of them may be probed.

import { button, chip, el, panel } from '../../components.js';

function subnetRow({ cidr, interface: device, gateway, approved }, onApprove) {
  const details = [device, gateway && `gateway ${gateway}`].filter(Boolean).join(' · ');
  return el('li', { class: 'row apart', 'data-row': cidr, tabindex: '-1' },
    el('div', { class: 'wrap' }, el('div', { class: 'mono' }, cidr), details && el('div', { class: 'dim small' }, details)),
    approved ? chip('Approved', 'aqua')
      : button('Approve', () => onApprove(cidr), { 'data-key': `${cidr}-approve`, 'aria-label': `Approve ${cidr}` }));
}

const absentRow = (cidr) => el('li', { class: 'row apart', 'data-row': cidr, tabindex: '-1' },
  el('div', null, el('div', { class: 'mono' }, cidr), el('div', { class: 'dim small' }, 'Not connected now')), chip('Approved', 'dim'));

/** subnets is that of model.ScansResponse; approved is the stored list, or undefined. */
export function ranges(subnets, approved = [], onApprove) {
  const absent = approved.filter((cidr) => !subnets.some((subnet) => subnet.cidr === cidr));
  const waiting = subnets.some((subnet) => !subnet.approved);
  return panel({ tone: waiting ? 'amber' : undefined, class: 'stack tight' },
    el('h2', null, 'Approved ranges'),
    el('span', { class: 'dim' }, 'Probes go only to private networks this machine is on and that you approved here.'),
    subnets.length + absent.length
      ? el('ul', { class: 'ranges' }, subnets.map((subnet) => subnetRow(subnet, onApprove)), absent.map(absentRow))
      : el('span', null, 'This machine is on no private network.'));
}
