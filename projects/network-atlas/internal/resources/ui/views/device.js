import { el, empty } from '../components.js';

export default {
  title: 'Device',
  mount(root) {
    root.append(el('div', { class: 'stack' }, el('h1', null, 'Device'), empty('Not built yet', 'This view comes in a later change.')));
  },
};
