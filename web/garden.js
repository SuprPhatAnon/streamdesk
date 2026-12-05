'use strict';
const chatGarden=(()=>{
 const root=document.getElementById('chat-garden'),art='/static/garden-lab-assets/';
 const defaults={enabled:true,position:'bottom-center',width:100,size:76,scale:100,pageSeconds:10,names:true};
 const sizes={chat:48,follower:57,sub:72,legend:99},types=gardenCommon.types;
 const reduced=matchMedia('(prefers-reduced-motion: reduce)');
 let config=defaults,master=true,live={plants:[]},preview=null,offset=0,page=0,lastPage=Date.now(),last=0,mode=false,ground=19;
 const members=new Map(),bed=document.createElement('div'),soil=document.createElement('div'),sign=document.createElement('span'),jail=document.createElement('div');
 bed.className='garden-characters';soil.className='garden-ground';sign.className='garden-sign';sign.textContent='PREVIEW';
 for(const command of gardenCommon.commands){const code=document.createElement('code');code.textContent=command;soil.append(code)}
 jail.className='garden-jail';jail.setAttribute('aria-label','Garden jail');const jailSign=document.createElement('span');jailSign.textContent='JAIL';jail.append(jailSign);
 root.replaceChildren(jail,bed,soil,sign);
 const hash=id=>{let h=0;for(const c of id)h=(h*31+c.charCodeAt(0))>>>0;return h};
 const picture=(file,cls)=>{const img=document.createElement('img');img.className=cls;img.alt='';img.src=file.startsWith('/garden-images/')||(file==='/static/garden-lab-assets/phatanon-king-v1.png'||file===gardenCommon.botImage)?file:art+file;return img};
 function create(person){
  const node=document.createElement('div'),sprite=document.createElement('div'),label=document.createElement('span'),heart=document.createElement('span'),sentence=document.createElement('span');
  node.className='garden-member';node.dataset.id=person.id;sprite.className='garden-sprite';label.className='garden-name';heart.className='garden-heart';heart.textContent='♥';heart.hidden=true;heart.setAttribute('aria-label','Hug');sentence.className='garden-sentence';sentence.hidden=true;node.append(sprite,label,sentence,heart);bed.append(node);
  const seed=hash(person.id);
  return {node,sprite,label,sentence,heart,person,x:(seed%1000)/1000*root.clientWidth,direction:seed%2?1:-1,speed:3+(seed%376)/100,phase:(seed%97)/97,duration:1.7+(seed%101)/100,height:4+seed%6,key:'',arrived:null,visual:''};
 }
 function groups(people){
  const all=new Map(people.map(p=>[p.id,p])),used=new Set(),out=[];
  for(const p of people){if(used.has(p.id))continue;const group=[p];used.add(p.id);const other=all.get(p.partner);if(other&&other.partner===p.id&&!used.has(other.id)){group.push(other);used.add(other.id)}out.push(group)}return out;
 }
 function sync(){
  const now=Date.now()+offset;
  if(preview&&Date.parse(preview.expiresAt)<=now)preview=null;
  if(mode!==!!preview){members.clear();bed.replaceChildren();mode=!!preview}
  const data=preview||live;
  const people=Array.isArray(data.plants)&&Date.parse(data.expiresAt)>now?data.plants:[];
  root.hidden=!master||!config.enabled||!people.length;
  if(root.hidden){members.clear();bed.replaceChildren();return}
  root.dataset.position=config.position;root.style.width=`${config.width}vw`;sign.hidden=!preview;
  soil.style.fontSize=Math.min(10,Math.max(6,(root.clientWidth-8)/9.6))+'px';
  ground=Math.ceil(soil.getBoundingClientRect().height);root.style.setProperty('--garden-ground-height',ground+'px');
  const factor=Math.min(config.scale/100,Math.max(.25,(innerHeight-ground-60)/99));
  root.style.height=`${99*factor+ground+60}px`;
  const grouped=groups(people),pinned=grouped.filter(group=>group.some(p=>p.pinned)).flat(),pages=[[...pinned]];for(const group of grouped.filter(group=>!group.some(p=>p.pinned))){if(pages.at(-1).length+group.length>60)pages.push([...pinned]);pages.at(-1).push(...group)}
  const selected=pages[page%pages.length],ids=new Set(selected.map(p=>p.id));
  for(const [id,m]of members)if(!ids.has(id)){m.node.remove();members.delete(id)}
  for(const person of selected){
   let m=members.get(person.id);if(!m){m=create(person);members.set(person.id,m)}m.person=person;
   const tier=Object.hasOwn(sizes,person.tier)?person.tier:'chat',character=tier==='legend'?'kiwi':types.includes(person.character)?person.character:types[hash(person.id)%6];
   m.size=(tier==='legend'&&person.image===gardenCommon.botImage?gardenCommon.botSize:sizes[tier])*factor;m.node.style.width=m.node.style.height=m.size+'px';m.node.dataset.character=character;m.node.dataset.tier=tier;
   m.label.textContent=person.name;m.label.hidden=!config.names&&!jailed(m);m.node.setAttribute('aria-label',person.name+', '+tier);
   const custom=tier==='legend'&&(/^\/garden-images\/[a-f0-9]{64}\.png$/.test(person.image||'')||person.image==='/static/garden-lab-assets/phatanon-king-v1.png'||person.image===gardenCommon.botImage)?person.image:null;
   const visual=JSON.stringify([character,tier,person.vip,person.moderator,custom]);
   if(m.visual!==visual){m.visual=visual;m.sprite.replaceChildren();if(tier!=='legend'&&person.vip)m.sprite.append(picture('wings-v1.png','garden-wings'));m.sprite.append(picture(custom||(character==='kiwi'?'kiwi-queen-v1.png':character+'-v2.png'),'garden-body'));if(tier!=='legend'&&person.moderator)m.sprite.append(picture('mallet-v1.png','garden-mallet'))}
  }
  for(const m of members.values())draw(m,now);
 }
 function jailed(m,now=Date.now()+offset){return Date.parse(m.person.jailUntil)>now}
 function sameZone(a,b,now=Date.now()+offset){return jailed(a,now)===jailed(b,now)}
 function bounds(m){return gardenCommon.bounds(root.clientWidth,m.size,jailed(m))}
 function partner(m){const other=members.get(m.person.partner);return other&&other.person.partner===m.person.id&&sameZone(m,other)?other:null}
 function leader(m){const other=partner(m);return other&&other.person.id<m.person.id?other:m}
 function pairOffset(m,other){return (m.size+other.size)*.22*Math.min(bounds(m).scale,bounds(other).scale)}
 function action(m,now){const a=m.person.action;return a&&Date.parse(a.ends)>now?a:null}
 function advance(m,dt,now){
  if(leader(m)!==m)return;
  const b=bounds(m),other=partner(m),raw=action(m,now),key=raw?JSON.stringify(raw):'';
  if(key!==m.key){m.key=key;m.arrived=null}
  const a=raw?.name==='hug'&&m.arrived!==null&&now-m.arrived>=1500?null:raw;
  let min=b.min,max=b.max;
  if(other){const p=bounds(other),offset=pairOffset(m,other);min=Math.max(min,p.min-offset);max=Math.min(max,p.max-offset)}
  if(!reduced.matches){
   if(a?.name==='hug'){
    const target=members.get(a.target);
    if(target&&sameZone(m,target,now)){const goal=Math.max(min,Math.min(max,target.x+(target.size-m.size)/2+(m.x<target.x?-1:1)*(target.size+m.size)*.22));
     if(target===m||target===other||Math.abs(goal-m.x)<3){if(m.arrived===null)m.arrived=now}
     else if(m.arrived===null){m.direction=Math.sign(goal-m.x);m.x+=m.direction*Math.min(Math.abs(goal-m.x),180*dt)}
    }
   }else if(a?.name!=='dance') {m.x+=m.direction*m.speed*dt;if(m.x<=min)m.direction=1;if(m.x>=max)m.direction=-1}
   m.phase=(m.phase+dt/m.duration)%1;
  }else if(a?.name==='hug'&&m.arrived===null)m.arrived=now;
  m.x=Math.max(min,Math.min(Math.max(min,max),m.x));
 }
 function draw(m,now){
  const owner=leader(m),raw=action(owner,now),a=raw?.name==='hug'&&owner.arrived!==null&&now-owner.arrived>=1500?null:raw,b=bounds(m),dance=!reduced.matches&&a?.name==='dance',elapsed=a?(now-Date.parse(a.started))/1000:0;
  const phase=dance?(elapsed/.3)%1:owner.phase,flight=Math.sin(Math.PI*phase),landing=Math.pow(Math.abs(2*phase-1),10);
  const lift=reduced.matches?0:Math.max(0,flight)*(dance?12:owner.height),sway=dance?Math.sin(elapsed*Math.PI*5)*4:0;
  const sx=reduced.matches?1:1+.10*landing-.025*flight,sy=reduced.matches?1:1-.08*landing+.025*flight;
  const facing=dance?(Math.sin(elapsed*Math.PI*5)>=0?1:-1):owner.direction;
  m.node.style.transform=`translate(${Math.max(b.min,Math.min(b.max,m.x+sway)).toFixed(2)}px,${(-lift).toFixed(2)}px) scale(${b.scale})`;
  m.sprite.style.transform=`scale(${(sx*facing).toFixed(4)},${sy.toFixed(4)})`;
  const inside=jailed(m,now);
  m.node.dataset.jailed=String(inside);m.sentence.hidden=!inside;m.sentence.textContent=inside?gardenCommon.remaining(Date.parse(m.person.jailUntil),now):'';
  m.label.hidden=!config.names&&!inside;
  m.node.dataset.direction=facing>0?'right':'left';m.node.dataset.partner=partner(m)?.person.id||'';m.node.dataset.action=a?.name|| (partner(m)?'paired':'roam');
  m.heart.hidden=!(a?.name==='hug'&&owner.arrived!==null&&now-owner.arrived<1500);m.heart.style.bottom=`${Math.max(m.size,owner.size,members.get(a?.target)?.size||0)+26}px`;m.node.style.zIndex=m.heart.hidden?'':'5';
 }
 function frame(now){
  const dt=last?Math.min((now-last)/1000,.05):0;last=now;
  if(!root.hidden){const time=Date.now()+offset;for(const m of members.values())advance(m,dt,time);
   for(const m of members.values()){const owner=leader(m);if(owner!==m){const target=owner.x+pairOffset(owner,m);m.x=reduced.matches?target:m.x+Math.sign(target-m.x)*Math.min(Math.abs(target-m.x),180*dt);m.direction=owner.direction}}
   for(const m of members.values())draw(m,time);
  }requestAnimationFrame(frame);
 }
 function configure(value,enabled){config={...defaults,...value};if(!value?.scale)config.scale=100;master=enabled;sync()}
 function update(data,serverOffset=0,test=false){offset=serverOffset;if(test)preview=data;else live=data||{plants:[]};sync()}
 function clearPreview(){preview=null;sync()}
 setInterval(()=>{if(Date.now()-lastPage>=config.pageSeconds*1000){page++;lastPage=Date.now()}sync()},1000);
 window.addEventListener('resize',sync);reduced.addEventListener('change',sync);requestAnimationFrame(frame);
 return {configure,update,clearPreview};
})();
