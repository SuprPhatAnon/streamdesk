"use strict";

// Move existing controls, never clone them: edits, uploads, and the preview stay alive.
const dashboardGroups = [
  {name:'Overview', description:'Preview your overlay and see recent activity.', routes:[['overview','Overview']]},
  {name:'Alerts', description:'Choose what viewers see and hear on stream.', routes:[['alerts','Default alerts'],['subscription-settings','Subscriptions'],['bits-settings','Bits'],['layout-settings','Layout & sound'],['emote-settings','Emotes']]},
  {name:'Media', description:'Upload, preview, and manage the files used by your alerts.', routes:[['media-settings','Media library']]},
  {name:'Chat', description:'Manage bot replies, personal welcomes, and your chat garden.', routes:[['commands','Commands'],['first-chats','First-chat greetings'],['garden-settings','Chat garden']]},
  {name:'Rewards', description:'Customize reward alerts and manage rewards on Twitch.', routes:[['reward-alerts','Reward alerts'],['reward-management','Manage rewards']]},
  {name:'Connection', description:'Connect your channel and bot, and check event subscriptions.', routes:[['connection','Connection']]},
];
let dashboardRoute = 'overview';
let dashboardSaving = false;

function dashboardNavigate(route, push = true) {
  const group = dashboardGroups.find(g => g.routes.some(([id]) => id === route)) || dashboardGroups[0];
  if (!group.routes.some(([id]) => id === route)) route = group.routes[0][0];
  if (route !== 'media-settings') stopLibraryPreview();
  dashboardRoute = route;
  if (route === 'media-settings') document.dispatchEvent(new Event('media-library-open'));
  for (const g of dashboardGroups) {
    document.getElementById('tabs-'+g.routes[0][0]).hidden = g !== group || g.routes.length === 1;
    const link = document.getElementById('nav-'+g.routes[0][0]);
    link.classList.toggle('active', g === group);
    if (g === group) link.setAttribute('aria-current','page'); else link.removeAttribute('aria-current');
    for (const [id] of g.routes) {
      document.getElementById(id).hidden = id !== route;
      const tab = document.getElementById('tab-'+id);
      tab.setAttribute('aria-selected', String(id === route));
      tab.tabIndex = id === route ? 0 : -1;
    }
  }
  document.getElementById('dashboard-title').textContent = group.name;
  document.getElementById('dashboard-description').textContent = group.description;
  if (push && location.hash !== '#'+route) window.history.pushState(null,'','#'+route);
}

function dashboardReveal(control) {
  const panel = control.closest('.dashboard-panel');
  if (panel) dashboardNavigate(panel.id);
  for (let parent = control.parentElement; parent; parent = parent.parentElement) {
    if (parent.tagName === 'DETAILS') parent.open = true;
  }
}

function updateSaveState() {
  const button = document.getElementById('save-settings');
  button.disabled = dashboardSaving || !dirty || !settings;
  button.textContent = dashboardSaving ? 'Saving…' : 'Save all changes';
  document.getElementById('save-status').textContent = dashboardSaving ? 'Saving dashboard settings…' : dirty ? 'Unsaved changes' : 'All changes saved';
  document.getElementById('dashboard-save-bar').classList.toggle('has-changes',dirty);
}

(() => {
  const form = document.getElementById('settings-form');
  const alerts = document.getElementById('alerts');
  const pane = (id, title, nodes, description) => {
    const section = document.createElement('section');section.id=id;
    const heading=document.createElement('div');heading.className='section-heading';
    const text=document.createElement('div'),h=document.createElement('h2');h.textContent=title;text.append(h);
    if(description){const p=document.createElement('p');p.textContent=description;text.append(p)}
    heading.append(text);section.append(heading,...nodes);form.insertBefore(section,alerts);
    return section;
  };
  pane('layout-settings','Layout & sound',[alerts.querySelector('.layout-settings'),alerts.querySelector('.ad-settings')],'Set the overlay position, volume, and ad countdown.');
  pane('emote-settings','Emote effects',[document.getElementById('emote-bounce-settings').parentElement]);
  const library=document.getElementById('media-library').parentElement;
  pane('media-settings','Media library',[library],'Manage the videos and sounds used by your alerts.');
  pane('subscription-settings','Subscription tiers',[document.getElementById('subscription-tier-list').parentElement]);
  pane('bits-settings','Bits overrides',[document.getElementById('bit-rule-list').parentElement]);
  pane('reward-alerts','Reward alerts',[alerts.querySelector('.rewards-panel')],'Customize alerts and check-ins without changing availability on Twitch.');
  alerts.querySelector('h2').textContent='Default alerts';
  const previewMessage=document.getElementById('preview-text').parentElement;
  previewMessage.className='preview-message';
  document.querySelector('.preview-panel').append(previewMessage);
  const immediate=document.createElement('p');immediate.className='action-scope';immediate.textContent='Actions in this tab apply directly to Twitch. Each reward and game group has its own save button.';
  document.getElementById('reward-management').prepend(immediate);
  const nav=document.getElementById('dashboard-navigation'),tabs=document.getElementById('dashboard-tabs');
  for(const group of dashboardGroups){
    const first=group.routes[0][0],link=document.createElement('a');link.id='nav-'+first;link.href='#'+first;link.dataset.dashboardRoute=first;link.textContent=group.name;nav.append(link);
    const bar=document.createElement('div');bar.id='tabs-'+first;bar.className='dashboard-tablist';bar.setAttribute('role','tablist');bar.setAttribute('aria-label',group.name+' settings');
    for(const [id,title] of group.routes){
      const panel=document.getElementById(id);panel.classList.add('dashboard-panel');panel.setAttribute('role','tabpanel');panel.setAttribute('aria-labelledby',group.routes.length===1?link.id:'tab-'+id);
      const button=document.createElement('button');button.type='button';button.id='tab-'+id;button.textContent=title;button.dataset.dashboardRoute=id;button.setAttribute('role','tab');button.setAttribute('aria-controls',id);bar.append(button);
    }
    bar.addEventListener('keydown',event=>{
      if(!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return;
      const buttons=[...bar.children];let index=buttons.indexOf(document.activeElement);if(index<0)return;
      event.preventDefault();index=event.key==='Home'?0:event.key==='End'?buttons.length-1:(index+(event.key==='ArrowRight'?1:-1)+buttons.length)%buttons.length;
      dashboardNavigate(buttons[index].dataset.dashboardRoute);buttons[index].focus();
    });
    tabs.append(bar);
  }
  document.addEventListener('click',event=>{
    const target=event.target.closest('[data-dashboard-route]');
    if(target){event.preventDefault();dashboardNavigate(target.dataset.dashboardRoute);window.scrollTo({top:0,behavior:'instant'})}
    setTimeout(updateSaveState,0);
  });
  document.addEventListener('input',()=>queueMicrotask(updateSaveState));
  const restore=()=>dashboardNavigate(location.hash.slice(1)||'overview',false);
  window.addEventListener('popstate',restore);window.addEventListener('hashchange',restore);restore();
  form.noValidate=true;
})();
