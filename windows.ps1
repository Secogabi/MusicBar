param([switch]$VolumeOnly)
$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [Text.Encoding]::UTF8
[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
$manager = $null
if (-not $VolumeOnly) {
try {
 Add-Type -AssemblyName System.Runtime.WindowsRuntime
 $null = [Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager,Windows.Media.Control,ContentType=WindowsRuntime]
 $null = [Windows.Media.Control.GlobalSystemMediaTransportControlsSessionMediaProperties,Windows.Media.Control,ContentType=WindowsRuntime]
 $null = [Windows.Storage.Streams.IRandomAccessStreamWithContentType,Windows.Storage.Streams,ContentType=WindowsRuntime]
 $null = [Windows.Storage.Streams.DataReader,Windows.Storage.Streams,ContentType=WindowsRuntime]
 $asTask = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.IsGenericMethodDefinition -and $_.GetGenericArguments().Count -eq 1 -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' } | Select-Object -First 1
 function Await($op,[Type]$type,[int]$timeout=2500) { $task = $asTask.MakeGenericMethod($type).Invoke($null,@($op)); if (-not $task.Wait($timeout)) {throw 'Media API timeout'}; return ,$task.Result }
 $manager = Await ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager]::RequestAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager])
} catch { $initError = $_.Exception.Message }
}
# Core Audio per-process session volume; no global volume change.
$audioOK = $false
try {
 Add-Type -TypeDefinition @'
using System;
using System.Diagnostics;
using System.Runtime.InteropServices;
public static class MBAudio {
 [ComImport,Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")] class Enumerator {}
 [ComImport,Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IEnum { void EnumAudioEndpoints(int flow,int mask,out IntPtr devs); void GetDefaultAudioEndpoint(int flow,int role,out IDevice device); }
 [ComImport,Guid("D666063F-1587-4E43-81F1-B948E807363F"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IDevice { void Activate(ref Guid iid,int ctx,IntPtr p,[MarshalAs(UnmanagedType.IUnknown)] out object obj); }
 [ComImport,Guid("77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IManager { void GetAudioSessionControl(ref Guid g,int f,out IntPtr p); void GetSimpleAudioVolume(ref Guid g,int f,out IntPtr p); void GetSessionEnumerator(out ISessions e); }
 [ComImport,Guid("E2F5BB11-0570-40CA-ACDD-3AA01277DEE8"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface ISessions {void GetCount(out int n);void GetSession(int i,[MarshalAs(UnmanagedType.IUnknown)]out object c);}
 [ComImport,Guid("BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IControl2 {void GetState(out int s);void GetDisplayName(out IntPtr s);void SetDisplayName(IntPtr s,ref Guid g);void GetIconPath(out IntPtr s);void SetIconPath(IntPtr s,ref Guid g);void GetGroupingParam(out Guid g);void SetGroupingParam(ref Guid g,ref Guid c);void RegisterAudioSessionNotification(IntPtr p);void UnregisterAudioSessionNotification(IntPtr p);void GetSessionIdentifier(out IntPtr p);void GetSessionInstanceIdentifier(out IntPtr p);void GetProcessId(out uint p);}
 [ComImport,Guid("87CE5498-68D6-44E5-9215-6DA47EF883D8"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IVolume {void SetMasterVolume(float v,ref Guid g);void GetMasterVolume(out float v);void SetMute([MarshalAs(UnmanagedType.Bool)]bool mute,ref Guid g);void GetMute([MarshalAs(UnmanagedType.Bool)]out bool mute);}
 [ComImport,Guid("C02216F6-8C67-4B5B-9D00-D008E73E0064"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IMeter {void GetPeakValue(out float p);}
 public static float[] Read(float set) {float v=-1, peak=0; object en=null,dev=null,mgr=null,sess=null;try{en=new Enumerator();IDevice d;((IEnum)en).GetDefaultAudioEndpoint(0,1,out d);dev=d;Guid id=typeof(IManager).GUID;d.Activate(ref id,23,IntPtr.Zero,out mgr);ISessions s;((IManager)mgr).GetSessionEnumerator(out s);sess=s;int n;s.GetCount(out n);for(int i=0;i<n;i++){object c=null;try{s.GetSession(i,out c);uint pid;((IControl2)c).GetProcessId(out pid);using(var p=Process.GetProcessById((int)pid)){if(!String.Equals(p.ProcessName,"Spotify",StringComparison.OrdinalIgnoreCase))continue;}var vol=(IVolume)c;Guid g=Guid.Empty;if(set>=0)vol.SetMasterVolume(set,ref g);float current;vol.GetMasterVolume(out current);float pk=0;try{((IMeter)c).GetPeakValue(out pk);}catch{}if(v<0||pk>peak)v=current;peak=Math.Max(peak,pk);}catch{}finally{Release(c);}}}catch{}finally{Release(sess);Release(mgr);Release(dev);Release(en);}return new float[]{v,peak};}
 static void Release(object o){if(o!=null && Marshal.IsComObject(o))try{Marshal.ReleaseComObject(o);}catch{}}
}
'@
 $audioOK = $true
} catch {}
if ($VolumeOnly) {
 while ($null -ne ($line = [Console]::ReadLine())) {
  try {$a=ConvertFrom-Json $line; if($audioOK -and $a.cmd -eq 'volume') {$null=[MBAudio]::Read([single][Math]::Max(0,[Math]::Min(1,[double]$a.value)))}} catch {}
  [Console]::WriteLine('{}')
 }
 exit
}
try {Add-Type -AssemblyName System.Drawing} catch {}
$artLog=Join-Path (Join-Path $env:APPDATA 'MusicBar') 'artwork-status.txt'
$lastKey = ''; $lastArt = ''; $lastArtAttempt=[DateTime]::MinValue; $sentKey=$null; $sentArt=$null; $lastMissingKey=$null
while ($null -ne ($line = [Console]::ReadLine())) {
 $result = @{title='';artist='';album='';player='';art='';playing=$false;position=0;duration=0;volume=$null;peak=$null;message='Open Spotify or another supported media player.'}
 try {
  $a = ConvertFrom-Json $line
  if ($null -eq $manager) {throw "Media API initialization failed: $initError"}
  $s = $manager.GetSessions() | Where-Object { $_.SourceAppUserModelId -match 'Spotify' } | Select-Object -First 1
  if ($null -eq $s) { $s = $manager.GetCurrentSession() }
  if ($null -ne $s) {
   $spotify = $s.SourceAppUserModelId -match 'Spotify'
   switch ($a.cmd) {
    'toggle' { $null = Await ($s.TryTogglePlayPauseAsync()) ([bool]) }
    'next' { $null = Await ($s.TrySkipNextAsync()) ([bool]) }
    'previous' { $null = Await ($s.TrySkipPreviousAsync()) ([bool]) }
    'seek' { $null = Await ($s.TryChangePlaybackPositionAsync([long]($a.value*10000000))) ([bool]) }
   }
   $m = Await ($s.TryGetMediaPropertiesAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionMediaProperties])
   $t = $s.GetTimelineProperties(); $p = $s.GetPlaybackInfo(); $sampledAt = [DateTimeOffset]::UtcNow
   $result.title = [string]$m.Title; $result.artist=[string]$m.Artist;$result.album=[string]$m.AlbumTitle; $result.player=if($spotify){'Spotify'}else{[string]$s.SourceAppUserModelId};$result.playing=([string]$p.PlaybackStatus -eq 'Playing');$result.duration=[Math]::Max(0,($t.EndTime-$t.StartTime).TotalSeconds);$pos=($t.Position-$t.StartTime).TotalSeconds
   if($result.playing -and $result.duration -gt 0){$pos += [Math]::Max(0,($sampledAt-$t.LastUpdatedTime).TotalSeconds)}
   $result.position=[Math]::Max(0,[Math]::Min($result.duration,$pos));$result.sampledAtMs=$sampledAt.ToUnixTimeMilliseconds();$result.message=''
   $key=$result.title+'|'+$result.artist+'|'+$result.album+'|'+$result.player
   if($key -ne $lastKey){$lastKey=$key;$lastArt='';$lastArtAttempt=[DateTime]::MinValue}
   if(!$lastArt -and $null -ne $m.Thumbnail -and ([DateTime]::UtcNow-$lastArtAttempt).TotalSeconds -ge 3){
    $lastArtAttempt=[DateTime]::UtcNow;$stream=$null;$inputStream=$null;$reader=$null;$managed=$null;$memory=$null
    try {
     $stream=Await ($m.Thumbnail.OpenReadAsync()) ([Windows.Storage.Streams.IRandomAccessStreamWithContentType]) 1600
     if($stream.Size -gt 0 -and $stream.Size -le 8000000){
      $inputStream=$stream.GetInputStreamAt(0)
      try {
       $reader=[Windows.Storage.Streams.DataReader]::new($inputStream)
       $loaded=Await ($reader.LoadAsync([uint32]$stream.Size)) ([uint32]) 1600
       $bytes=New-Object byte[] ([int]$loaded);$reader.ReadBytes($bytes)
       if($bytes.Length -lt 5 -or $loaded -ne $stream.Size){throw "Incomplete thumbnail"}
      } catch {
       $inputStream=$stream.GetInputStreamAt(0)
       $managed=[System.IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($inputStream)
       $memory=New-Object System.IO.MemoryStream;$managed.CopyTo($memory);$bytes=$memory.ToArray()
      }
      if($bytes.Length -gt 4){
       $mime=if($bytes[0] -eq 137 -and $bytes[1] -eq 80){'image/png'}elseif($bytes[0] -eq 71 -and $bytes[1] -eq 73){'image/gif'}else{'image/jpeg'}
       $src=$null;$img=$null;$thumb=$null;$dest=$null
       try {
        $src=[System.IO.MemoryStream]::new([byte[]]$bytes);$img=[System.Drawing.Image]::FromStream($src);$thumb=New-Object System.Drawing.Bitmap($img,256,256);$dest=New-Object System.IO.MemoryStream;$thumb.Save($dest,[System.Drawing.Imaging.ImageFormat]::Png);$bytes=$dest.ToArray();$mime='image/png'
       } catch {if($mime -eq 'image/jpeg' -and -not ($bytes[0] -eq 255 -and $bytes[1] -eq 216)){throw 'Unsupported thumbnail encoding'}} finally {foreach($obj in @($thumb,$img,$dest,$src)){if($null -ne $obj){try{$obj.Dispose()}catch{}}}}
       $lastArt='data:'+$mime+';base64,'+[Convert]::ToBase64String($bytes)
       try {[IO.File]::WriteAllText($artLog,'Media session thumbnail received.')}catch{}
      }
     }
    } catch {try {[IO.File]::WriteAllText($artLog,'Thumbnail error: '+$_.Exception.Message)}catch{}} finally {foreach($obj in @($reader,$managed,$memory,$inputStream,$stream)){if($null -ne $obj){try{$obj.Dispose()}catch{}}}}

   }
   if($null -eq $m.Thumbnail -and $lastMissingKey -ne $key){$lastMissingKey=$key;try {[IO.File]::WriteAllText($artLog,'Player did not provide a thumbnail.')}catch{}}
   $result.art=$lastArt
   if($spotify -and $audioOK){$set=if($a.cmd -eq 'volume'){[single]$a.value}else{[single]-1};$levels=[MBAudio]::Read($set);if($levels[0] -ge 0){$result.volume=[double]$levels[0];$result.peak=[double]$levels[1]}}
  }
 } catch {$result.message=$_.Exception.Message}
 # The Go process retains the previous artwork for this exact media identity.
 $packetKey=$result.title+'|'+$result.artist+'|'+$result.album+'|'+$result.player
 if($null -ne $sentKey -and $packetKey -ceq $sentKey -and $result.art -ceq $sentArt){$null=$result.Remove('art');$result.artUnchanged=$true}
 else {$sentKey=$packetKey;$sentArt=$result.art}
 [Console]::WriteLine(($result | ConvertTo-Json -Compress -Depth 3))
}
