import { el, empty } from '../components.js';

export default {
  title: 'Changes',
  mount(root) {
    root.append(el('div', { class: 'stack' }, el('h1', null, 'Changes'), empty('Not built yet', 'This view comes in a later change.')));
  },
};
