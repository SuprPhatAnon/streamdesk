"use strict";
let mediaLibrary={files:[],bytes:0,limit:1073741824};
async function loadMedia(){mediaLibrary=await api('/api/media');renderMediaLibrary();}
function mediaFields(card,rule,kind){
 const box=node('details','alert-media-settings');box.mediaRule=rule;box.append(node('summary','','Video & sound'));
 const libraryLink=node('a','hint','Upload and manage files in Media');libraryLink.href='#media-settings';libraryLink.dataset.dashboardRoute='media-settings';box.append(libraryLink);
 const config=()=>rule.media||(rule.media={video:'',audio:'',volume:100,muteVideo:false});
 const selection=field(box,'Media selection','select',rule.media?.combined?'combined':'separate',v=>{config().combined=v==='combined'});
 selection.setAttribute('aria-label','Media selection');
 selectOptions(selection,[['separate','Separate pools — one video and one sound'],['combined','Combined pool — one video or sound']],rule.media?.combined?'combined':'separate');
 box.append(node('p','hint','Combined pool picks one file from all videos and sounds below, using their weights. Separate pools pick a video and a sound independently. Switching modes keeps your files and weights.'));
 for(const [key,label] of [['video','Video'],['audio','Sound']]){
  const poolKey=key==='video'?'videos':'audios';
  const area=node('div','media-choices');box.append(area);
  function renderChoices(){
   area.replaceChildren();
   const pool=rule.media?.[poolKey];
   const rows=pool?.length?pool:[{file:rule.media?.[key]||''}];
   rows.forEach((entry,index)=>{
    const row=node('div','media-choice');area.append(row);
    const select=field(row,pool?.length?`${label} ${index+1}`:label,'select',entry.file,v=>{
     if(pool?.length)entry.file=v;else config()[key]=v;
    });
    select.setAttribute('aria-label',pool?.length?`${label} ${index+1}`:label);
    const choices=[['','None'],...mediaLibrary.files.filter(f=>f.kind===key).map(f=>[f.id,f.name])];
    if(entry.file&&!choices.some(c=>c[0]===entry.file))choices.push([entry.file,'Missing file — upload again in Media']);
    selectOptions(select,choices,entry.file);
    if(pool?.length){
     field(row,`${label} ${index+1} weight (optional)`,'number',entry.weight||'',v=>{entry.weight=v},{min:1,max:1000,step:1,placeholder:'1'});
     const remove=node('button','','Remove '+label.toLowerCase());remove.type='button';remove.onclick=()=>{pool.splice(index,1);dirty=true;renderChoices()};row.append(remove);
    }
   });
   const add=node('button','','Add '+label.toLowerCase()+' alternative');add.type='button';add.disabled=rows.length>=50;
   add.onclick=()=>{
    const m=config();m[poolKey]||=[];
    if(m[key]){m[poolKey].push({file:m[key]});m[key]=''}
    m[poolKey].push({file:''});dirty=true;renderChoices();
   };area.append(add);
  }
  renderChoices();

 }
 field(box,'Media volume (%)','number',rule.media?.volume??100,v=>{config().volume=v},{min:0,max:100});
 field(box,'Mute video audio','checkbox',!!rule.media?.muteVideo,v=>{config().muteVideo=v});
 const position=field(box,'Video position','select',rule.media?.position||'bottom-right',v=>{config().position=v});
 selectOptions(position,[['top-left','Top left'],['top-right','Top right'],['bottom-left','Bottom left'],['bottom-right','Bottom right'],['center','Center']],rule.media?.position||'bottom-right');
 field(box,'Video size (%)','number',rule.media?.size||30,v=>{config().size=v},{min:10,max:50,step:1});
 const timing=field(box,'Playback timing','select',rule.media?.timing||(kind==='redeem'?'media':'fixed'),v=>{config().timing=v});
 selectOptions(timing,[['media','Match video / sound length'],['fixed','Use alert duration']],rule.media?.timing||(kind==='redeem'?'media':'fixed'));
 box.append(node('p','hint','Video size limits both width and height to this percentage of the OBS canvas, preserving proportions. Match length waits for both video and sound to finish, up to 120 seconds. Duration is the fallback when media cannot play or none is selected. Fixed timing cuts off media at the alert duration. Media volume multiplies master volume. MP4/WebM video; MP3/WAV/OGG sound.'));
 box.append(node('p','hint','Blank weight means 1; weight 3 is three times as likely as weight 1. In a combined pool, weights apply across all video and sound choices. Select a file for every row, or remove it, before saving. Up to 50 choices per type.'));
 const tts=()=>rule.tts||(rule.tts={enabled:false,source:'detail',rate:100,volume:100});
 field(box,'Enable text to speech (Amy)','checkbox',!!rule.tts?.enabled,v=>{tts().enabled=v});
 const source=field(box,'Speech text','select',rule.tts?.source||'detail',v=>{tts().source=v});source.setAttribute('aria-label','Speech text');selectOptions(source,[['detail','Viewer message only'],['message','Alert message only'],['both','Alert and viewer message']],rule.tts?.source||'detail');
 field(box,'Speech speed (%)','number',rule.tts?.rate??100,v=>{tts().rate=v},{min:75,max:150});
 field(box,'Speech volume (%)','number',rule.tts?.volume??100,v=>{tts().volume=v},{min:0,max:100});
 box.append(node('p','hint','Voice: en_US-amy-medium. Speech is limited to 240 characters and replaces uploaded sound and video audio. Blank viewer messages stay silent. Clear stops speech. Save changes before previewing.'));
 card.append(box);
}
let savedMediaSettings = null;
let mediaSearch = '', mediaFilter = 'all', mediaUploading = false;
function rememberMediaSettings(value){savedMediaSettings=JSON.parse(JSON.stringify(value));renderMediaLibrary();}
function mediaAttachments(value){
 const result=[];
 if(!value)return result;
 const add=(key,label,route,rule)=>{
  const m=rule?.media;if(!m)return;
  const ids=new Set([m.video,m.audio,...(m.videos||[]).map(c=>c.file),...(m.audios||[]).map(c=>c.file)].filter(Boolean));
  for(const id of ids)result.push({id,key,label,route,rule});
 };
 for(const [key,rule] of Object.entries(value.rules||{}))add('default:'+key,labels[key]||key,'alerts',rule);
 for(const [key,rule] of Object.entries(value.subscriptionRules||{})){
  const [kind,tier]=key.split(':');const tierName={prime:'Prime','1000':'Tier 1','2000':'Tier 2','3000':'Tier 3'}[tier]||tier;
  add('subscription:'+key,`${labels[kind]||kind} · ${tierName}`,'subscription-settings',rule);
 }
 (value.bitRules||[]).forEach((rule,i)=>add('bits:'+i,`Bits · ${rule.match==='minimum'?'at least':'exactly'} ${rule.amount}`,'bits-settings',rule));
 (value.rewards||[]).forEach(rule=>add('reward:'+rule.id,'Reward · '+rule.title,'reward-alerts',rule));
 (value.commands||[]).forEach(rule=>add('command:'+rule.name,'Command · '+rule.name,'commands',rule.alert));
 (value.firstChats||[]).forEach(rule=>add('greeting:'+rule.login,'Greeting · '+rule.login,'first-chats',rule.alert));
 return result;
}
function stopLibraryPreview(){
 document.querySelectorAll('#media-library video, #media-library audio').forEach(el=>{el.pause();el.removeAttribute('src');el.load();el.remove()});
 document.querySelectorAll('#media-library [data-media-preview]').forEach(button=>button.textContent='Preview');
}
function renderMediaLibrary(){
 const root=$('media-library');if(!root)return;
 stopLibraryPreview();root.replaceChildren();
 root.append(node('p','hint',`${(mediaLibrary.bytes/1048576).toFixed(1)} / ${(mediaLibrary.limit/1048576).toFixed(0)} MiB used. Uploads and deletions take effect immediately. Save alert changes to attach or detach files.`));
 const toolbar=node('div','media-library-tools');root.append(toolbar);
 const uploadLabel=node('label','','Upload media'),input=node('input');input.type='file';input.accept='.mp4,.webm,.mp3,.wav,.ogg';input.multiple=true;input.disabled=mediaUploading;uploadLabel.append(input);toolbar.append(uploadLabel);
 input.onchange=async()=>{
  const files=[...input.files];if(!files.length)return;
  if(files.some(file=>file.size>200*1024*1024)){notice('Maximum file size is 200 MiB.',true);input.value='';return}
  mediaUploading=true;input.disabled=true;let uploaded=0,error='';
  try{
   for(const file of files){
    notice(`Uploading ${uploaded+1} of ${files.length}: ${file.name}`);
    const r=await fetch('/api/media?name='+encodeURIComponent(file.name),{method:'POST',headers:{'X-Streamdesk':'1','Content-Type':'application/octet-stream'},body:file});
    if(!r.ok)throw Error(await r.text());await r.json();uploaded++;
   }
  }catch(e){error=e.message}
  finally{
   mediaUploading=false;
   try{await loadMedia();renderSettings()}catch(e){error=error||e.message}
   renderMediaLibrary();
   notice(error?`${uploaded} uploaded. ${error}`:`Uploaded ${uploaded} file${uploaded===1?'':'s'}. Select media in an alert, then save your changes.`,!!error);
  }
 };
 const refresh=node('button','','Refresh library');refresh.type='button';refresh.disabled=mediaUploading;
 refresh.onclick=async()=>{try{const state=await api('/api/state');rememberMediaSettings(state.settings);await loadMedia();renderSettings()}catch(e){notice(e.message,true)}};toolbar.append(refresh);
 const searchLabel=node('label','','Search media'),search=node('input');search.type='search';search.value=mediaSearch;search.placeholder='Find a file';search.oninput=()=>{mediaSearch=search.value;renderRows()};searchLabel.append(search);toolbar.append(searchLabel);
 const filterLabel=node('label','','Filter media'),filter=node('select');filter.setAttribute('aria-label','Filter media');filter.onchange=()=>{mediaFilter=filter.value;renderRows()};filterLabel.append(filter);toolbar.append(filterLabel);
 selectOptions(filter,[['all','All files'],['video','Videos'],['audio','Sounds'],['unused','Unused files']],mediaFilter);
 const list=node('div','media-library-list');root.append(list);
 function renderRows(){
  stopLibraryPreview();list.replaceChildren();
  const saved=mediaAttachments(savedMediaSettings),draft=mediaAttachments(settings);
  const shown=mediaLibrary.files.filter(f=>f.name.toLowerCase().includes(mediaSearch.toLowerCase())&&(mediaFilter==='all'||mediaFilter===f.kind||(mediaFilter==='unused'&&![...saved,...draft].some(a=>a.id===f.id))));
  if(!shown.length)list.append(node('p','empty',mediaLibrary.files.length?'No files match your filters.':'No media yet. Upload videos or sounds here, then select them in your alerts.'));
  for(const f of shown){
   const row=node('article','media-library-row');row.dataset.mediaId=f.id;
   const info=node('div','media-library-info');info.append(node('h3','',f.name),node('p','hint',`${f.kind==='video'?'Video':'Sound'} · ${(f.size/1048576).toFixed(1)} MiB`));row.append(info);
   const persisted=saved.filter(a=>a.id===f.id),editing=draft.filter(a=>a.id===f.id);
   const refs=[...persisted,...editing.filter(a=>!persisted.some(s=>s.key===a.key))];
   const usage=node('ul','media-attachments');info.append(usage);
   for(const ref of refs){
    const isSaved=persisted.some(a=>a.key===ref.key),current=editing.find(a=>a.key===ref.key);
    const item=node('li'),link=node('a','',ref.label);link.href='#'+ref.route;
    link.onclick=e=>{e.preventDefault();dashboardNavigate(ref.route);const match=mediaAttachments(settings).find(a=>a.key===ref.key&&a.id===f.id);if(match){const box=[...document.querySelectorAll('.alert-media-settings')].find(el=>el.mediaRule===match.rule);if(box){dashboardReveal(box);box.open=true;box.scrollIntoView({block:'center'});box.querySelector('summary').focus()}}};
    item.append(link,node('span','hint',isSaved?(current?' · Saved':' · Removal not saved'):' · Unsaved attachment'));usage.append(item);
   }
   if(!refs.length)info.append(node('p','hint','Not attached to any alert.'));
   const actions=node('div','media-library-actions'),preview=node('button','','Preview');preview.type='button';preview.dataset.mediaPreview='';
   preview.onclick=()=>{
    const playing=row.querySelector('video,audio');stopLibraryPreview();if(playing)return;
    const player=node(f.kind==='video'?'video':'audio','media-library-player');player.controls=true;player.preload='metadata';player.src='/media/'+encodeURIComponent(f.id);player.setAttribute('aria-label','Preview '+f.name);row.append(player);preview.textContent='Close preview';
    player.play().catch(()=>notice('Press play in the media controls to preview this file.'));
   };
   actions.append(preview);
   const remove=node('button','','Delete file');remove.type='button';remove.disabled=refs.length>0||mediaUploading;remove.title=refs.length?'Remove attachments and save before deleting.':'';
   remove.onclick=async()=>{if(!confirm(`Delete ${f.name}? This cannot be undone.`))return;try{await api('/api/media/'+encodeURIComponent(f.id),'DELETE');await loadMedia();renderSettings();notice('Media deleted.')}catch(e){notice(e.message,true)}};
   actions.append(remove);row.append(actions);list.append(row);
  }
 }
 renderRows();
}

function renderBitRules(){
 const root=$('bit-rule-list');root.replaceChildren();settings.bitRules||=[];
 settings.bitRules.forEach((rule,index)=>{
  const wrapper=node('div','bits-override');const matching=node('div','card-fields');
  const match=field(matching,'Match bits','select',rule.match,v=>{rule.match=v});selectOptions(match,[['exact','Exactly'],['minimum','At least']],rule.match);
  field(matching,'Bits amount','number',rule.amount,v=>{rule.amount=v},{min:1,max:1000000,required:''});wrapper.append(matching);
  renderRule(wrapper,'bits-override',rule,'Bits override',()=>{settings.bitRules.splice(index,1);dirty=true;renderBitRules()});root.append(wrapper);
 });
}

function renderSubscriptionTiers(){
 const root=$('subscription-tier-list');root.replaceChildren();settings.subscriptionRules||={};
 for(const [kind,label] of [['subscription','New subscriptions'],['resub','Resubscriptions']]){
  const group=node('details','panel subscription-tier-group');group.append(node('summary','',label));
  for(const [tier,title] of [['prime','Prime'],['1000','Tier 1'],['2000','Tier 2'],['3000','Tier 3']]){
   const key=kind+':'+tier,wrapper=node('div','subscription-tier');wrapper.dataset.ruleKey=key;
   field(wrapper,'Customize '+title,'checkbox',!!settings.subscriptionRules[key],v=>{if(v)settings.subscriptionRules[key]=JSON.parse(JSON.stringify(settings.rules[kind]));else delete settings.subscriptionRules[key];dirty=true;const open=[...root.querySelectorAll('details.subscription-tier-group')].map(n=>n.open);renderSubscriptionTiers();root.querySelectorAll('details.subscription-tier-group').forEach((n,i)=>n.open=open[i])});
   if(settings.subscriptionRules[key])renderRule(wrapper,kind,settings.subscriptionRules[key],title,null,{tier});
   else wrapper.append(node('p','hint','Uses the default '+label.toLowerCase()+' alert.'));
   group.append(wrapper);
  }
  root.append(group);
 }
}
