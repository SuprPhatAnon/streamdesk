(() => {
 'use strict';
 const $ = id => document.getElementById(id);
 const art = '/static/garden-lab-assets/';
 const produce = gardenCommon.types;
 const tiers = {chat:48,follower:57,sub:72,legend:99};
 const members = new Map(), departed = new Map();
 let serial=0, paused=matchMedia('(prefers-reduced-motion: reduce)').matches, last=0;
 const random=(low,high)=>low+Math.random()*(high-low);
 let adUntil=0,clockOffset=0,choices=Object.create(null);
 try{const saved=JSON.parse(localStorage.getItem('streamdesk-garden-lab-choices')||'{}');if(saved&&typeof saved==='object'&&!Array.isArray(saved))choices=Object.fromEntries(Object.entries(saved).filter(([,type])=>produce.includes(type)))}catch{}
 const now=()=>Date.now()+clockOffset,key=m=>m.name.toLowerCase(),jailed=m=>!!m&&m.jailUntil>now();
 const sameZone=(a,b)=>jailed(a)===jailed(b),partner=m=>m.partner&&sameZone(m,m.partner)?m.partner:null,leader=m=>m.leader&&sameZone(m,m.leader)?m.leader:m;
 const saveChoices=()=>{try{localStorage.setItem('streamdesk-garden-lab-choices',JSON.stringify(choices))}catch{$('status').textContent='Browser storage is unavailable; choices last only in this page.'}};
 function setCharacter(m,type){if(m.tier==='legend')return;const selected=produce.includes(type)?type:produce[Math.floor(Math.random()*produce.length)];m.node.dataset.character=selected;m.sprite.querySelector('.body-art').src=art+`${selected}-v2.png`;}
 for(const command of gardenCommon.commands){const code=document.createElement('code');code.textContent=command;document.querySelector('.command-reference').append(code)}
 $('jail-message').value=gardenCommon.jailMessage;$('jail-extension-message').value=gardenCommon.jailExtendedMessage;

 function syncPause(){ $('pause').textContent=paused?'Resume motion':'Pause motion'; $('pause').setAttribute('aria-pressed',String(paused)); }
 function picture(file,cls){const img=document.createElement('img');img.src=art+file;img.alt='';img.className=cls;img.draggable=false;img.addEventListener('error',()=>{$('status').textContent='An artwork file could not load. Reload after rebuilding Streamdesk.'});return img;}
 function remove(id,force=false){const m=members.get(id);if(!m)return;if(m.pinned&&!force){$('status').textContent='PhatAnon always stays in the garden.';return;}release(m);for(const other of members.values())if(other.target===m)reset(other);m.node.remove();m.row.remove();members.delete(id);departed.set(id,m);updateCount();}
 function updateCount(){
  $('count').textContent=`${members.size} member${members.size===1?'':'s'}`;
  const selected=$('command-member').value;
  $('command-member').replaceChildren(...[...members.entries(),...departed.entries()].map(([id,m])=>{const option=document.createElement('option');option.value=id;option.textContent=m.name+(departed.has(id)?' (left)':'');return option;}));
  if(members.has(Number(selected))||departed.has(Number(selected)))$('command-member').value=selected;
 }
 function reset(m){m.action=partner(m)?'paired':'roam';m.target=null;m.elapsed=0;m.heart.hidden=true;m.node.style.zIndex='';}
 function release(m){if(m.partner){const other=m.partner;m.partner=null;other.partner=null;other.leader=null;reset(other);}m.leader=null;reset(m);}
 function royalPair(){
  const host=[...members.values()].find(m=>m.pinned),queen=[...members.values()].find(m=>m.name.toLowerCase()==='kiwibern27');
  if(!host||!queen)return null;
  if(host.partner!==queen||queen.partner!==host){release(host);release(queen);host.partner=queen;queen.partner=host;queen.leader=host;queen.offset=(host.size+queen.size)*.22*Math.min(bounds(host).scale,bounds(queen).scale);reset(host);reset(queen)}
  return {host,queen};
 }
 function command(value){
  royalPair();
  const id=Number($('command-member').value),m=members.get(id)||departed.get(id);
  if(!m){$('status').textContent='Add a member first.';return;}
  if(m.bot){$('status').textContent='PhatBotSlim messages do not run garden commands.';return;}
  const match=value.trim().match(/^!(dance|leave|rejoin|change|hug|together|jail|adjail)(?:\s+(.+))?$/i);
  if(!match){$('status').textContent='Use !dance, !leave, !rejoin, !change Type, !hug Name, !together [Name], or !jail [Name].';return;}
  const action=match[1].toLowerCase(),name=(match[2]||'').replace(/^@/,'').trim();
  if(action==='change'&&!name){$('status').textContent=`${m.name}: Use !change <type>, for example !change carrot. Types: strawberry, tomato, carrot, eggplant, pumpkin, cucumber. Use !change random to return to automatic selection.`;return;}
  if(action==='adjail'&&adUntil<=now())return;
  if(['dance','leave','rejoin','adjail'].includes(action)&&name){$('status').textContent=`!${action} does not take a name.`;return;}
  if(action==='rejoin'){
   if(members.has(id)){$('status').textContent=`${m.name} is already in the garden.`;return;}
   if(members.size>=60){$('status').textContent='The garden is full. Remove someone first.';return;}
   if(m.tier==='legend'&&[...members.values()].some(other=>other.name.toLowerCase()===m.name.toLowerCase())){$('status').textContent='KiwiBern27 is already in the garden.';return;}
   departed.delete(id);members.set(id,m);$('characters').append(m.node);$('roster').append(m.row);updateCount();draw(m);
   $('status').textContent=`${m.name} rejoined the garden.`;return;
  }
  if(action==='jail'||action==='adjail'){
   const matches=name?[...members.values()].filter(other=>other.name.toLowerCase()===name.toLowerCase()):members.has(id)?[m]:[];
   if(matches.length!==1){$('status').textContent='Choose a present member by their unique chat name, or !jail for yourself.';return;}
   const target=matches[0],extended=jailed(target);if(action==='adjail'){if(target.jailUntil>=adUntil)return;target.jailUntil=adUntil}else target.jailUntil=Math.max(now(),target.jailUntil||0)+gardenCommon.jailMilliseconds;
   reset(target);if(target.partner)reset(target.partner);for(const other of members.values())if(other.target===target)reset(other);
   if(action==='adjail'){$('status').textContent='';return;}
   const template=$(extended?'jail-extension-message':'jail-message').value||(extended?gardenCommon.jailExtendedMessage:gardenCommon.jailMessage);
   $('status').textContent=template.replace(/\{user\}|\{remaining\}/g,token=>token==='{user}'?target.name:gardenCommon.remaining(target.jailUntil,now()));return;
  }
  if(departed.has(id)){$('status').textContent='Use !rejoin to return to the garden first.';return;}
  if(action==='leave'){if(m.pinned){$('status').textContent='PhatAnon always stays in the garden.';return;}remove(id);$('status').textContent=`${m.name} left the garden.`;return;}
  if(action==='change'){
   const type=name.toLowerCase();
   if(type!=='random'&&!produce.includes(type)){$('status').textContent=`Choose a type: ${produce.join(', ')}, random.`;return;}
   for(const member of [m,partner(m)].filter(Boolean))if(member.tier!=='legend'){
    if(type==='random')delete choices[key(member)];else choices[key(member)]=type;setCharacter(member,type);
   }
   saveChoices();$('status').textContent=`Character type changed to ${type}. Legends keep their custom artwork.`;return;
  }
  let target;
  if(action==='hug'||(action==='together'&&name)){
   const matches=[...members.values()].filter(other=>other.name.toLowerCase()===name.toLowerCase());
   if(matches.length!==1||matches[0]===m){$('status').textContent='Choose another member by their unique chat name.';return;}
   target=matches[0];
   if(!sameZone(m,target)){$('status').textContent='You cannot cross the jail fence. Wait until you are in the same area.';return;}
   if(action==='together'&&target.partner&&target.partner!==m){$('status').textContent='That member is already together with someone. They can use !together to separate first.';return;}
  }
  if(action==='together'){
   const royals=royalPair();if(royals&&[m,target].some(p=>p===royals.host||p===royals.queen)){$('status').textContent='PhatAnon and KiwiBern27 automatically stay together while both are present.';return;}
   if(jailed(m)||jailed(m.partner)||jailed(target)){$('status').textContent='Your pairing is saved during jail. Wait until both sentences end to change partners.';return;}
   const previous=m.partner;
   if(!name&&!previous){$('status').textContent='Use !together Name to pair with someone.';return;}
   release(m);
   if(!name||target===previous){$('status').textContent=`${m.name} is moving separately now.`;return;}
  }
  const actor=leader(m);
  reset(actor);
  actor.action=action;actor.target=target;actor.elapsed=0;actor.approachSide=target&&actor.x<target.x?-1:1;
  if(action==='hug'&&target===partner(m)){actor.action='heart';actor.heartHeight=Math.max(m.size,target.size)+26;}
  $('status').textContent=action==='dance'?`${m.name}${partner(m)?' and '+partner(m).name:''} ${partner(m)?'are':'is'} dancing!`:`${m.name} is heading to ${target.name}.`;
 }

 function add(tier,options={}){
  if(members.size>=60){$('status').textContent='The test garden is full (60 members). Remove someone or clear it to add more.';return;}
  const legend=tier==='legend';
  if(legend&&!options.pinned&&!options.bot&&[...members.values()].some(m=>m.name.toLowerCase()==='kiwibern27')){$('status').textContent='KiwiBern27 is already in the garden.';return;}
  const id=++serial,size=options.bot?gardenCommon.botSize:tiers[tier];
  const name=options.bot?'PhatBotSlim':options.pinned?'PhatAnon':legend?'KiwiBern27':(options.name??$('member-name').value.trim())||`${{chat:'Chatter',follower:'Follower',sub:'Subscriber'}[tier]}${id}`;
  if(!options.pinned&&name.toLowerCase()==='phatanon'){$('status').textContent='PhatAnon is already in the garden.';return;}
  if(name.toLowerCase()==='phatbotslim'&&(!options.bot||[...members.values()].some(m=>m.bot))){$('status').textContent='Use the PhatBotSlim button; only one bot may be present.';return;}
  const choice=Object.hasOwn(choices,name.toLowerCase())?choices[name.toLowerCase()]:options.character??$('character').value;
  const character=legend?'kiwi':produce.includes(choice)?choice:produce[Math.floor(Math.random()*produce.length)];
  const mod=options.mod??$('moderator').checked,vip=options.vip??$('vip').checked;
  const node=document.createElement('div');node.className='member';node.dataset.tier=tier;node.dataset.name=name;node.dataset.character=character;node.style.width=node.style.height=`${size}px`;
  node.setAttribute('role','img');node.setAttribute('aria-label',`${name}, ${tier}${mod?', moderator':''}${vip?', VIP':''}`);
  const sprite=document.createElement('div');sprite.className='sprite';
  if(!legend&&vip)sprite.append(picture('wings-v1.png','wings'));
  sprite.append(picture(options.bot?'phatbotslim-robot-v1.png':options.pinned?'phatanon-king-v1.png':legend?'kiwi-queen-v1.png':`${character}-v2.png`,'body-art'));
  if(!legend&&mod)sprite.append(picture('mallet-v1.png','mallet'));
  const heart=document.createElement('span');heart.className='hug-heart';heart.textContent='♥';heart.hidden=true;heart.setAttribute('aria-label','Hug');
  const label=document.createElement('span');label.className='member-name';label.textContent=name;
  const sentence=document.createElement('span');sentence.className='garden-sentence';sentence.hidden=true;
  node.append(sprite,label,sentence,heart);$('characters').append(node);
  const row=document.createElement('li'),text=document.createElement('span'),role=document.createElement('small'),del=document.createElement('button');
  text.textContent=name;role.textContent=`${tier}${mod?' · MOD':''}${vip?' · VIP':''}`;del.textContent='×';del.setAttribute('aria-label',`Remove ${name}`);del.disabled=!!options.pinned;del.onclick=()=>remove(id);row.append(text,role,del);$('roster').append(row);
  const m={id,name,bot:!!options.bot,pinned:!!options.pinned,heart,sentence,jailUntil:0,mod,vip,originalTier:legend?'chat':tier,action:"roam",elapsed:0,partner:null,leader:null,target:null,node,sprite,row,tier,size,x:random(0,Math.max(0,$('characters').clientWidth-size)),direction:Math.random()<.5?-1:1,speed:random(3,6.75),phase:random(0,1),duration:random(1.7,2.7),height:random(4,9)};
  members.set(id,m);$('status').textContent='';updateCount();draw(m,0);return m;
 }
 function bounds(m){return gardenCommon.bounds($('characters').clientWidth,m.size,jailed(m));}
 function advance(m,dt){
  if(leader(m)!==m)return;
  const b=bounds(m);let min=b.min,max=b.max;
  if(partner(m)){const other=partner(m),p=bounds(other);min=Math.max(min,p.min-other.offset);max=Math.min(max,p.max-other.offset);}
  m.elapsed+=dt;
  if(m.action==='dance'){
   if(m.elapsed>=4)reset(m);
  }else if(m.action==='hug'||m.action==='together'){
   const target=m.target;if(!target||!sameZone(m,target)){reset(m);return;}const t=bounds(target);
   const goal=Math.max(min,Math.min(max,target.x+target.size*t.scale/2-m.size*b.scale/2+m.approachSide*(m.size*b.scale+target.size*t.scale)*.22));
   const distance=goal-m.x;
   if(Math.abs(distance)>2){m.direction=Math.sign(distance);m.x+=m.direction*Math.min(Math.abs(distance),180*dt);}
   else if(dt>0){
    if(m.action==='hug'){m.action='heart';m.elapsed=0;m.heartHeight=Math.max(m.size,partner(m)?.size||0,target.size)+26;}
    else{
     if(target.partner){reset(m);return;}
     reset(target);m.partner=target;target.partner=m;m.leader=target;
     m.offset=m.x-target.x;
     m.action=target.action='paired';m.target=null;
    }
   }
  }else if(m.action==='heart'){
   if(m.elapsed>=1.5)reset(m);
  }else{
   m.x+=m.direction*m.speed*dt;
   if(m.x<=min)m.direction=1;if(m.x>=max)m.direction=-1;
  }
  m.x=Math.max(min,Math.min(Math.max(min,max),m.x));
  m.phase=(m.phase+dt/m.duration)%1;
 }
 function draw(m){
  const actor=leader(m),b=bounds(m),dance=actor.action==='dance',phase=dance?(actor.elapsed/.3)%1:actor.phase;
  m.heart.hidden=actor.action!=='heart';m.node.style.zIndex=actor.action==='heart'?'5':'';m.heart.style.bottom=`${actor.heartHeight||m.size+26}px`;
  const flight=Math.sin(Math.PI*phase),landing=Math.pow(Math.abs(2*phase-1),10);
  const lift=paused?0:Math.max(0,flight)*(dance?12:leader(m).height);
  const sway=!paused&&dance?Math.sin(actor.elapsed*Math.PI*5)*4:0;
  const sx=paused?1:1+.10*landing-.025*flight,sy=paused?1:1-.08*landing+.025*flight;
  const facing=dance?(Math.sin(actor.elapsed*Math.PI*5)>=0?1:-1):m.direction;
  m.node.dataset.jailed=String(jailed(m));m.sentence.hidden=!jailed(m);m.sentence.textContent=jailed(m)?gardenCommon.remaining(m.jailUntil,now()):'';
  m.node.dataset.action=['paired','roam'].includes(actor.action)?(partner(m)?'paired':'roam'):actor.action;m.node.dataset.partner=partner(m)?.name||'';m.node.dataset.direction=facing>0?'right':'left';
  m.node.style.transformOrigin='0 100%';
  m.node.style.transform=`translate(${Math.max(b.min,Math.min(b.max,m.x+sway)).toFixed(2)}px, ${(-lift).toFixed(2)}px) scale(${b.scale})`;
  m.sprite.style.transform=`scale(${(sx*facing).toFixed(4)},${sy.toFixed(4)})`;
 }
 function frame(now){
  royalPair();
  $('ad-state').textContent=adUntil>Date.now()+clockOffset?'Simulated ad break: '+gardenCommon.remaining(adUntil,Date.now()+clockOffset):'No simulated ad break';
  const dt=paused?0:last?Math.min((now-last)/1000,.05):0;last=now;
  for(const m of members.values())advance(m,dt);
  for(const m of members.values())if(leader(m)!==m){const owner=leader(m);m.x=owner.x+m.offset;m.direction=owner.direction;m.phase=owner.phase;}
  for(const m of members.values())draw(m);
  requestAnimationFrame(frame);
 }
 function addStreamer(){return add('legend',{pinned:true,mod:false,vip:false})}
 function clear(keepStreamer=true){for(const id of [...members.keys()])remove(id,true);departed.clear();if(keepStreamer)addStreamer();updateCount();$('status').textContent='';}
 function demo(){clear(false);add('chat',{name:'BerryNice',character:'strawberry',mod:false,vip:false});add('follower',{name:'CoolCucumber',character:'cucumber',mod:false,vip:true});add('sub',{name:'CarrotCaptain',character:'carrot',mod:true,vip:false});add('legend',{mod:false,vip:false});addStreamer();add('legend',{bot:true,mod:false,vip:false});}
 document.querySelectorAll('[data-tier]').forEach(button=>button.addEventListener('click',()=>add(button.dataset.tier)));
 $('command-form').onsubmit=event=>{event.preventDefault();command($('command-text').value);};
 $('pause').onclick=()=>{paused=!paused;syncPause();};$('clear').onclick=clear;$('demo').onclick=demo;
 $('names').onchange=()=>{$('characters').classList.toggle('hide-names',!$('names').checked);};
 $('advance-time').onclick=()=>{clockOffset+=gardenCommon.jailMilliseconds;for(const m of members.values()){reset(m);draw(m)}$('status').textContent='Local clock advanced five minutes.'};
 $('new-stream').onclick=()=>{adUntil=0;for(const m of [...members.values(),...departed.values()]){release(m);m.jailUntil=0;if(m.tier!=='legend')setCharacter(m,choices[key(m)]);if(departed.has(m.id)){departed.delete(m.id);members.set(m.id,m);$('characters').append(m.node);$('roster').append(m.row)}}updateCount();$('status').textContent='New simulated stream: sentences and pairs reset; saved character choices remain.'};
 $('reset-choices').onclick=()=>{choices=Object.create(null);saveChoices();for(const m of [...members.values(),...departed.values()])setCharacter(m,'random');$('status').textContent='Saved local character choices cleared.'};
 function tierArt(m,tier,image){m.tier=tier;m.size=tiers[tier];m.node.style.width=m.node.style.height=m.size+'px';m.node.dataset.tier=tier;m.sprite.replaceChildren();if(tier!=='legend'&&m.vip)m.sprite.append(picture('wings-v1.png','wings'));const body=picture(tier==='legend'?'kiwi-queen-v1.png':'strawberry-v2.png','body-art');if(image)body.src=image;m.sprite.append(body);if(tier!=='legend'&&m.mod)m.sprite.append(picture('mallet-v1.png','mallet'));m.node.dataset.character=tier==='legend'?'kiwi':'strawberry';if(tier!=='legend')setCharacter(m,choices[key(m)]);m.row.querySelector('small').textContent=tier;m.node.setAttribute('aria-label',`${m.name}, ${tier}`);draw(m)}
 $('promote').onclick=async()=>{const m=members.get(Number($('command-member').value));if(!m||m.pinned||m.bot){$('status').textContent='Choose a present member other than the permanent streamer.';return}const file=$('legend-art').files[0];let url;if(file){if(!['image/png','image/jpeg','image/gif'].includes(file.type)||file.size>8*1024*1024){$('status').textContent='Use PNG, JPEG, or GIF up to 8 MiB.';return}try{url=await new Promise((resolve,reject)=>{const reader=new FileReader();reader.onload=()=>resolve(reader.result);reader.onerror=reject;reader.readAsDataURL(file)});const img=new Image();img.src=url;await img.decode();if(img.naturalWidth>2048||img.naturalHeight>2048)throw new Error();}catch{$('status').textContent='Use a valid image up to 2048 × 2048 pixels.';return}}
 m.artURL=url;delete choices[key(m)];saveChoices();tierArt(m,'legend',url);$('status').textContent=`${m.name} is a local legend. Previous character choice cleared.`};
 $('demote').onclick=()=>{const m=members.get(Number($('command-member').value));if(!m||m.pinned||m.bot||m.tier!=='legend'){$('status').textContent='Choose a present legend first.';return}delete choices[key(m)];saveChoices();m.artURL=null;tierArt(m,m.originalTier);$('status').textContent=`${m.name} returned to automatic characters.`};
 $('start-ad').onclick=()=>{const seconds=Number($('ad-seconds').value);if(!Number.isInteger(seconds)||seconds<1||seconds>180){$('status').textContent='Choose an ad duration from 1 to 180 seconds.';return}adUntil=now()+seconds*1000;};
 $('add-bot').onclick=()=>add('legend',{bot:true,mod:false,vip:false});
 syncPause();demo();requestAnimationFrame(frame);
})();
