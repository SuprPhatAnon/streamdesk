'use strict';
(()=>{
 const root=document.getElementById('garden-legends'),status=document.getElementById('legend-status');
 let entries=[];
 const say=(text,error=false)=>{status.textContent=text;status.classList.toggle('error',error)};
 function element(tag,text){const el=document.createElement(tag);if(text!==undefined)el.textContent=text;return el}
 function render(){
  root.replaceChildren();for(const entry of entries)root.append(editor(entry));root.append(editor(null));
 }
 function editor(entry){
  const row=element('div');row.className='legend-editor';row.dataset.login=entry?.login||'';
  const heading=element('h4',entry?entry.login:'Add legendary member');
  const preview=element('img');preview.className='legend-preview';preview.alt=entry?entry.login+' artwork':'New legendary artwork';preview.hidden=!entry;if(entry)preview.src=entry.image;
  const fields=element('div');fields.className='legend-fields';
  const nameLabel=element('label','Twitch username'),name=element('input');name.type='text';name.value=entry?.login||'';name.maxLength=25;name.placeholder='e.g. kiwibern27';name.autocomplete='off';name.setAttribute('form','legend-editor-form');nameLabel.append(name);
  const fileLabel=element('label',entry?'Replace image':'Legend image'),file=element('input');file.type='file';file.accept='image/png,image/jpeg,image/gif';file.setAttribute('form','legend-editor-form');fileLabel.append(file);
  const actions=element('div');actions.className='legend-actions';const save=element('button',entry?'Save member':'Add member');save.type='button';actions.append(save);
  let selected=null,reading=0;
  file.onchange=()=>{const version=++reading;selected=file.files[0]||null;if(!selected){preview.hidden=!entry;if(entry)preview.src=entry.image;return}if(selected.size>8*1024*1024){say('Choose an image smaller than 8 MiB.',true);selected=null;file.value='';return}const reader=new FileReader();reader.onload=()=>{if(version===reading){preview.src=reader.result;preview.hidden=false}};reader.readAsDataURL(selected)};
  const busy=value=>{for(const el of row.querySelectorAll('input,button'))el.disabled=value};
  save.onclick=async()=>{
   const login=name.value.trim().replace(/^@/,'').toLowerCase();
   if(!/^[a-z0-9_]{1,25}$/.test(login)){say('Enter a valid Twitch username.',true);name.focus();return}
   if(!entry&&!selected){say('Choose an image for the new member.',true);file.focus();return}
   if(entries.some(other=>other.login===login&&other.login!==entry?.login)){say('That member already exists. Edit their saved entry instead.',true);return}
   busy(true);say('Saving legendary member…');
   try{
    const previous=entry?'?'+new URLSearchParams({previous:entry.login}):'';
    const response=await fetch('/api/garden/legends/'+encodeURIComponent(login)+previous,{method:'PUT',headers:{'X-Streamdesk':'1','Content-Type':selected?.type||'application/octet-stream'},body:selected||undefined});
    if(!response.ok)throw new Error(await response.text());entries=await response.json();render();say('Legendary member saved. The live garden is updated.');
   }catch(error){say(error.message,true);busy(false)}
  };
  if(entry){const remove=element('button','Remove member');remove.type='button';actions.append(remove);remove.onclick=async()=>{
   busy(true);try{const response=await fetch('/api/garden/legends/'+encodeURIComponent(entry.login),{method:'DELETE',headers:{'X-Streamdesk':'1'}});if(!response.ok)throw new Error(await response.text());entries=await response.json();render();say('Legendary member removed. They now use their normal garden character.')}catch(error){say(error.message,true);busy(false)}
  }}
  row.onkeydown=event=>{if(event.key==='Enter'&&event.target===name){event.preventDefault();save.click()}};
  fields.append(nameLabel,fileLabel,actions);row.append(heading,preview,fields);return row;
 }
 async function load(){try{const response=await fetch('/api/garden/legends');if(!response.ok)throw new Error(await response.text());entries=await response.json();render();say('')}catch(error){say('Could not load legendary members. '+error.message,true)}}
 document.getElementById('reload-legends').onclick=load;load();
})();
