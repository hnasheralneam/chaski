/** The example group chat: the reader answers for Sam, and may change their mind. */
export function relay(root) {
  const reply = root.querySelector('#relay-reply'), state = root.querySelector('#relay-state');
  root.querySelectorAll('[data-relay]').forEach((button) => button.addEventListener('click', () => {
    const allow = button.dataset.relay === 'allow';
    reply.hidden = !allow;
    state.textContent = allow ? 'Shared this once. The next question comes to you again.' : 'Declined. Nothing was sent to the group.';
  }));
}
