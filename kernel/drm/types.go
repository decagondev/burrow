//go:build ignore

// types.go - what uapi.go is made from (see its first lines): the structs,
// request codes and values of <drm/drm.h>, <drm/drm_mode.h>, <drm/drm_fourcc.h>,
// <linux/dma-buf.h> and <linux/sync_file.h> that kernel/drm answers. Never built.
package drm

/*
#define _GNU_SOURCE
#include <fcntl.h>
#include <drm/drm.h>
#include <drm/drm_mode.h>
#include <drm/drm_fourcc.h>
#include <linux/dma-buf.h>
#include <linux/sync_file.h>
*/
import "C"

// What programs pass.
type (
	Version                  C.struct_drm_version
	Unique                   C.struct_drm_unique
	Auth                     C.struct_drm_auth
	ClientInfo               C.struct_drm_client
	SetVersionArg            C.struct_drm_set_version
	GemClose                 C.struct_drm_gem_close
	GemFlink                 C.struct_drm_gem_flink
	GemOpen                  C.struct_drm_gem_open
	GetCap                   C.struct_drm_get_cap
	SetClientCap             C.struct_drm_set_client_cap
	PrimeHandle              C.struct_drm_prime_handle
	WaitVblankReq            C.struct_drm_wait_vblank_request
	WaitVblankReply          C.struct_drm_wait_vblank_reply
	CrtcGetSequence          C.struct_drm_crtc_get_sequence
	CrtcQueueSequence        C.struct_drm_crtc_queue_sequence
	Event                    C.struct_drm_event
	EventVblank              C.struct_drm_event_vblank
	EventCrtcSequence        C.struct_drm_event_crtc_sequence
	SyncobjCreate            C.struct_drm_syncobj_create
	SyncobjDestroy           C.struct_drm_syncobj_destroy
	SyncobjHandle            C.struct_drm_syncobj_handle
	SyncobjWait              C.struct_drm_syncobj_wait
	SyncobjArray             C.struct_drm_syncobj_array
	SyncobjTimelineWait      C.struct_drm_syncobj_timeline_wait
	SyncobjTimelineArray     C.struct_drm_syncobj_timeline_array
	SyncobjTransfer          C.struct_drm_syncobj_transfer
	SyncobjEventfd           C.struct_drm_syncobj_eventfd
	ModeInfo                 C.struct_drm_mode_modeinfo
	ModeCardRes              C.struct_drm_mode_card_res
	ModeCrtc                 C.struct_drm_mode_crtc
	ModeCursor               C.struct_drm_mode_cursor
	ModeCursor2              C.struct_drm_mode_cursor2
	ModeCrtcLut              C.struct_drm_mode_crtc_lut
	ModeGetEncoder           C.struct_drm_mode_get_encoder
	ModeGetConnector         C.struct_drm_mode_get_connector
	ModeGetProperty          C.struct_drm_mode_get_property
	ModePropertyEnum         C.struct_drm_mode_property_enum
	ModeConnectorSetProperty C.struct_drm_mode_connector_set_property
	ModeGetBlob              C.struct_drm_mode_get_blob
	ModeFbCmd                C.struct_drm_mode_fb_cmd
	ModeFbCmd2               C.struct_drm_mode_fb_cmd2
	ModePageFlip             C.struct_drm_mode_crtc_page_flip
	ModeFbDirty              C.struct_drm_mode_fb_dirty_cmd
	ModeCreateDumb           C.struct_drm_mode_create_dumb
	ModeMapDumb              C.struct_drm_mode_map_dumb
	ModeDestroyDumb          C.struct_drm_mode_destroy_dumb
	ModeGetPlaneRes          C.struct_drm_mode_get_plane_res
	ModeGetPlane             C.struct_drm_mode_get_plane
	ModeSetPlane             C.struct_drm_mode_set_plane
	ModeObjGetProperties     C.struct_drm_mode_obj_get_properties
	ModeObjSetProperty       C.struct_drm_mode_obj_set_property
	ModeAtomic               C.struct_drm_mode_atomic
	ModeCreateBlob           C.struct_drm_mode_create_blob
	ModeDestroyBlob          C.struct_drm_mode_destroy_blob
	ModeCloseFb              C.struct_drm_mode_closefb
	ModeRect                 C.struct_drm_mode_rect
	FormatModifierBlob       C.struct_drm_format_modifier_blob
	FormatModifier           C.struct_drm_format_modifier
	ClipRect                 C.struct_drm_clip_rect
	DmaBufSync               C.struct_dma_buf_sync
	DmaBufExportSyncFile     C.struct_dma_buf_export_sync_file
	DmaBufImportSyncFile     C.struct_dma_buf_import_sync_file
	SyncMergeData            C.struct_sync_merge_data
	SyncFenceInfo            C.struct_sync_fence_info
	SyncFileInfo             C.struct_sync_file_info
)

// Request codes.
const (
	ioVersion               = C.DRM_IOCTL_VERSION
	ioGetUnique             = C.DRM_IOCTL_GET_UNIQUE
	ioGetMagic              = C.DRM_IOCTL_GET_MAGIC
	ioGetClient             = C.DRM_IOCTL_GET_CLIENT
	ioSetVersion            = C.DRM_IOCTL_SET_VERSION
	ioGemClose              = C.DRM_IOCTL_GEM_CLOSE
	ioGemFlink              = C.DRM_IOCTL_GEM_FLINK
	ioGemOpen               = C.DRM_IOCTL_GEM_OPEN
	ioGetCap                = C.DRM_IOCTL_GET_CAP
	ioSetClientCap          = C.DRM_IOCTL_SET_CLIENT_CAP
	ioAuthMagic             = C.DRM_IOCTL_AUTH_MAGIC
	ioSetMaster             = C.DRM_IOCTL_SET_MASTER
	ioDropMaster            = C.DRM_IOCTL_DROP_MASTER
	ioPrimeHandleToFd       = C.DRM_IOCTL_PRIME_HANDLE_TO_FD
	ioPrimeFdToHandle       = C.DRM_IOCTL_PRIME_FD_TO_HANDLE
	ioWaitVblank            = C.DRM_IOCTL_WAIT_VBLANK
	ioCrtcGetSequence       = C.DRM_IOCTL_CRTC_GET_SEQUENCE
	ioCrtcQueueSequence     = C.DRM_IOCTL_CRTC_QUEUE_SEQUENCE
	ioModeGetresources      = C.DRM_IOCTL_MODE_GETRESOURCES
	ioModeGetcrtc           = C.DRM_IOCTL_MODE_GETCRTC
	ioModeSetcrtc           = C.DRM_IOCTL_MODE_SETCRTC
	ioModeCursor            = C.DRM_IOCTL_MODE_CURSOR
	ioModeGetgamma          = C.DRM_IOCTL_MODE_GETGAMMA
	ioModeSetgamma          = C.DRM_IOCTL_MODE_SETGAMMA
	ioModeGetencoder        = C.DRM_IOCTL_MODE_GETENCODER
	ioModeGetconnector      = C.DRM_IOCTL_MODE_GETCONNECTOR
	ioModeGetproperty       = C.DRM_IOCTL_MODE_GETPROPERTY
	ioModeSetproperty       = C.DRM_IOCTL_MODE_SETPROPERTY
	ioModeGetpropblob       = C.DRM_IOCTL_MODE_GETPROPBLOB
	ioModeGetfb             = C.DRM_IOCTL_MODE_GETFB
	ioModeAddfb             = C.DRM_IOCTL_MODE_ADDFB
	ioModeRmfb              = C.DRM_IOCTL_MODE_RMFB
	ioModePageFlip          = C.DRM_IOCTL_MODE_PAGE_FLIP
	ioModeDirtyfb           = C.DRM_IOCTL_MODE_DIRTYFB
	ioModeCreateDumb        = C.DRM_IOCTL_MODE_CREATE_DUMB
	ioModeMapDumb           = C.DRM_IOCTL_MODE_MAP_DUMB
	ioModeDestroyDumb       = C.DRM_IOCTL_MODE_DESTROY_DUMB
	ioModeGetplaneresources = C.DRM_IOCTL_MODE_GETPLANERESOURCES
	ioModeGetplane          = C.DRM_IOCTL_MODE_GETPLANE
	ioModeSetplane          = C.DRM_IOCTL_MODE_SETPLANE
	ioModeAddfb2            = C.DRM_IOCTL_MODE_ADDFB2
	ioModeObjGetproperties  = C.DRM_IOCTL_MODE_OBJ_GETPROPERTIES
	ioModeObjSetproperty    = C.DRM_IOCTL_MODE_OBJ_SETPROPERTY
	ioModeCursor2           = C.DRM_IOCTL_MODE_CURSOR2
	ioModeAtomic            = C.DRM_IOCTL_MODE_ATOMIC
	ioModeCreatepropblob    = C.DRM_IOCTL_MODE_CREATEPROPBLOB
	ioModeDestroypropblob   = C.DRM_IOCTL_MODE_DESTROYPROPBLOB
	ioSyncobjCreate         = C.DRM_IOCTL_SYNCOBJ_CREATE
	ioSyncobjDestroy        = C.DRM_IOCTL_SYNCOBJ_DESTROY
	ioSyncobjHandleToFd     = C.DRM_IOCTL_SYNCOBJ_HANDLE_TO_FD
	ioSyncobjFdToHandle     = C.DRM_IOCTL_SYNCOBJ_FD_TO_HANDLE
	ioSyncobjWait           = C.DRM_IOCTL_SYNCOBJ_WAIT
	ioSyncobjReset          = C.DRM_IOCTL_SYNCOBJ_RESET
	ioSyncobjSignal         = C.DRM_IOCTL_SYNCOBJ_SIGNAL
	ioSyncobjTimelineWait   = C.DRM_IOCTL_SYNCOBJ_TIMELINE_WAIT
	ioSyncobjQuery          = C.DRM_IOCTL_SYNCOBJ_QUERY
	ioSyncobjTransfer       = C.DRM_IOCTL_SYNCOBJ_TRANSFER
	ioSyncobjTimelineSignal = C.DRM_IOCTL_SYNCOBJ_TIMELINE_SIGNAL
	ioSyncobjEventfd        = C.DRM_IOCTL_SYNCOBJ_EVENTFD
	ioModeGetfb2            = C.DRM_IOCTL_MODE_GETFB2
	ioModeClosefb           = C.DRM_IOCTL_MODE_CLOSEFB
	ioModeCreateLease       = C.DRM_IOCTL_MODE_CREATE_LEASE
	ioModeListLessees       = C.DRM_IOCTL_MODE_LIST_LESSEES
	ioModeGetLease          = C.DRM_IOCTL_MODE_GET_LEASE
	ioModeRevokeLease       = C.DRM_IOCTL_MODE_REVOKE_LEASE
	ioDmaBufSync            = C.DMA_BUF_IOCTL_SYNC
	ioDmaBufSetNameA        = C.DMA_BUF_SET_NAME_A
	ioDmaBufSetNameB        = C.DMA_BUF_SET_NAME_B
	ioDmaBufExportSyncFile  = C.DMA_BUF_IOCTL_EXPORT_SYNC_FILE
	ioDmaBufImportSyncFile  = C.DMA_BUF_IOCTL_IMPORT_SYNC_FILE
	ioSyncMerge             = C.SYNC_IOC_MERGE
	ioSyncFileInfo          = C.SYNC_IOC_FILE_INFO
)

// Values.
const (
	CapDumbBuffer                        = C.DRM_CAP_DUMB_BUFFER
	CapVblankHighCrtc                    = C.DRM_CAP_VBLANK_HIGH_CRTC
	CapDumbPreferredDepth                = C.DRM_CAP_DUMB_PREFERRED_DEPTH
	CapDumbPreferShadow                  = C.DRM_CAP_DUMB_PREFER_SHADOW
	CapPrime                             = C.DRM_CAP_PRIME
	CapTimestampMonotonic                = C.DRM_CAP_TIMESTAMP_MONOTONIC
	CapAsyncPageFlip                     = C.DRM_CAP_ASYNC_PAGE_FLIP
	CapAtomicAsyncPageFlip               = C.DRM_CAP_ATOMIC_ASYNC_PAGE_FLIP
	CapCursorWidth                       = C.DRM_CAP_CURSOR_WIDTH
	CapCursorHeight                      = C.DRM_CAP_CURSOR_HEIGHT
	CapAddfb2Modifiers                   = C.DRM_CAP_ADDFB2_MODIFIERS
	CapPageFlipTarget                    = C.DRM_CAP_PAGE_FLIP_TARGET
	CapCrtcInVblankEvent                 = C.DRM_CAP_CRTC_IN_VBLANK_EVENT
	CapSyncobj                           = C.DRM_CAP_SYNCOBJ
	CapSyncobjTimeline                   = C.DRM_CAP_SYNCOBJ_TIMELINE
	PrimeCapImport                       = C.DRM_PRIME_CAP_IMPORT
	PrimeCapExport                       = C.DRM_PRIME_CAP_EXPORT
	ClientCapStereo3d                    = C.DRM_CLIENT_CAP_STEREO_3D
	ClientCapUniversalPlanes             = C.DRM_CLIENT_CAP_UNIVERSAL_PLANES
	ClientCapAtomic                      = C.DRM_CLIENT_CAP_ATOMIC
	ClientCapAspectRatio                 = C.DRM_CLIENT_CAP_ASPECT_RATIO
	ClientCapWritebackConnectors         = C.DRM_CLIENT_CAP_WRITEBACK_CONNECTORS
	ClientCapCursorPlaneHotspot          = C.DRM_CLIENT_CAP_CURSOR_PLANE_HOTSPOT
	Cloexec                              = C.O_CLOEXEC
	Rdwr                                 = C.O_RDWR
	TypeVblank                           = C.DRM_EVENT_VBLANK
	TypeFlipComplete                     = C.DRM_EVENT_FLIP_COMPLETE
	TypeCrtcSequence                     = C.DRM_EVENT_CRTC_SEQUENCE
	SyncobjCreateSignaled                = C.DRM_SYNCOBJ_CREATE_SIGNALED
	SyncobjFdToHandleFlagsImportSyncFile = C.DRM_SYNCOBJ_FD_TO_HANDLE_FLAGS_IMPORT_SYNC_FILE
	SyncobjHandleToFdFlagsExportSyncFile = C.DRM_SYNCOBJ_HANDLE_TO_FD_FLAGS_EXPORT_SYNC_FILE
	SyncobjWaitFlagsWaitAll              = C.DRM_SYNCOBJ_WAIT_FLAGS_WAIT_ALL
	SyncobjWaitFlagsWaitForSubmit        = C.DRM_SYNCOBJ_WAIT_FLAGS_WAIT_FOR_SUBMIT
	SyncobjWaitFlagsWaitAvailable        = C.DRM_SYNCOBJ_WAIT_FLAGS_WAIT_AVAILABLE
	SyncobjWaitFlagsWaitDeadline         = C.DRM_SYNCOBJ_WAIT_FLAGS_WAIT_DEADLINE
	SyncobjQueryFlagsLastSubmitted       = C.DRM_SYNCOBJ_QUERY_FLAGS_LAST_SUBMITTED
	CrtcSequenceRelative                 = C.DRM_CRTC_SEQUENCE_RELATIVE
	CrtcSequenceNextOnMiss               = C.DRM_CRTC_SEQUENCE_NEXT_ON_MISS
	ModeTypePreferred                    = C.DRM_MODE_TYPE_PREFERRED
	ModeTypeDriver                       = C.DRM_MODE_TYPE_DRIVER
	ModeFlagPhsync                       = C.DRM_MODE_FLAG_PHSYNC
	ModeFlagNhsync                       = C.DRM_MODE_FLAG_NHSYNC
	ModeFlagPvsync                       = C.DRM_MODE_FLAG_PVSYNC
	ModeFlagNvsync                       = C.DRM_MODE_FLAG_NVSYNC
	ModeDpmsOn                           = C.DRM_MODE_DPMS_ON
	ModeDpmsStandby                      = C.DRM_MODE_DPMS_STANDBY
	ModeDpmsSuspend                      = C.DRM_MODE_DPMS_SUSPEND
	ModeDpmsOff                          = C.DRM_MODE_DPMS_OFF
	ModeConnectorUnknown                 = C.DRM_MODE_CONNECTOR_Unknown
	ModeConnectorVga                     = C.DRM_MODE_CONNECTOR_VGA
	ModeConnectorHdmia                   = C.DRM_MODE_CONNECTOR_HDMIA
	ModeConnectorDisplayPort             = C.DRM_MODE_CONNECTOR_DisplayPort
	ModeConnectorEDP                     = C.DRM_MODE_CONNECTOR_eDP
	ModeConnectorVirtual                 = C.DRM_MODE_CONNECTOR_VIRTUAL
	ModeEncoderNone                      = C.DRM_MODE_ENCODER_NONE
	ModeEncoderTmds                      = C.DRM_MODE_ENCODER_TMDS
	ModeEncoderVirtual                   = C.DRM_MODE_ENCODER_VIRTUAL
	ModeEncoderDac                       = C.DRM_MODE_ENCODER_DAC
	ModePropRange                        = C.DRM_MODE_PROP_RANGE
	ModePropImmutable                    = C.DRM_MODE_PROP_IMMUTABLE
	ModePropEnum                         = C.DRM_MODE_PROP_ENUM
	ModePropBlob                         = C.DRM_MODE_PROP_BLOB
	ModePropBitmask                      = C.DRM_MODE_PROP_BITMASK
	ModePropObject                       = C.DRM_MODE_PROP_OBJECT
	ModePropSignedRange                  = C.DRM_MODE_PROP_SIGNED_RANGE
	ModePropAtomic                       = C.DRM_MODE_PROP_ATOMIC
	ModeFbInterlaced                     = C.DRM_MODE_FB_INTERLACED
	ModeFbModifiers                      = C.DRM_MODE_FB_MODIFIERS
	ModeFbDirtyAnnotateCopy              = C.DRM_MODE_FB_DIRTY_ANNOTATE_COPY
	ModeFbDirtyAnnotateFill              = C.DRM_MODE_FB_DIRTY_ANNOTATE_FILL
	ModeFbDirtyMaxClips                  = C.DRM_MODE_FB_DIRTY_MAX_CLIPS
	ModeCursorBo                         = C.DRM_MODE_CURSOR_BO
	ModeCursorMove                       = C.DRM_MODE_CURSOR_MOVE
	ModeCursorFlags                      = C.DRM_MODE_CURSOR_FLAGS
	ModePageFlipEvent                    = C.DRM_MODE_PAGE_FLIP_EVENT
	ModePageFlipAsync                    = C.DRM_MODE_PAGE_FLIP_ASYNC
	ModePageFlipTargetAbsolute           = C.DRM_MODE_PAGE_FLIP_TARGET_ABSOLUTE
	ModePageFlipTargetRelative           = C.DRM_MODE_PAGE_FLIP_TARGET_RELATIVE
	ModePageFlipFlags                    = C.DRM_MODE_PAGE_FLIP_FLAGS
	ModeAtomicTestOnly                   = C.DRM_MODE_ATOMIC_TEST_ONLY
	ModeAtomicNonblock                   = C.DRM_MODE_ATOMIC_NONBLOCK
	ModeAtomicAllowModeset               = C.DRM_MODE_ATOMIC_ALLOW_MODESET
	ModeAtomicFlags                      = C.DRM_MODE_ATOMIC_FLAGS
	ModeObjectCrtc                       = C.DRM_MODE_OBJECT_CRTC
	ModeObjectConnector                  = C.DRM_MODE_OBJECT_CONNECTOR
	ModeObjectEncoder                    = C.DRM_MODE_OBJECT_ENCODER
	ModeObjectMode                       = C.DRM_MODE_OBJECT_MODE
	ModeObjectProperty                   = C.DRM_MODE_OBJECT_PROPERTY
	ModeObjectFb                         = C.DRM_MODE_OBJECT_FB
	ModeObjectBlob                       = C.DRM_MODE_OBJECT_BLOB
	ModeObjectPlane                      = C.DRM_MODE_OBJECT_PLANE
	ModeObjectAny                        = C.DRM_MODE_OBJECT_ANY
	FormatXrgb8888                       = C.DRM_FORMAT_XRGB8888
	FormatArgb8888                       = C.DRM_FORMAT_ARGB8888
	FormatXbgr8888                       = C.DRM_FORMAT_XBGR8888
	FormatAbgr8888                       = C.DRM_FORMAT_ABGR8888
	FormatRgb565                         = C.DRM_FORMAT_RGB565
	FormatRgb888                         = C.DRM_FORMAT_RGB888
	FormatBgr888                         = C.DRM_FORMAT_BGR888
	FormatC8                             = C.DRM_FORMAT_C8
	FormatXrgb1555                       = C.DRM_FORMAT_XRGB1555
	FormatXrgb2101010                    = C.DRM_FORMAT_XRGB2101010
	FormatModLinear                      = C.DRM_FORMAT_MOD_LINEAR
	FormatModInvalid                     = C.DRM_FORMAT_MOD_INVALID
	VblankRelative                       = C._DRM_VBLANK_RELATIVE
	VblankEvent                          = C._DRM_VBLANK_EVENT
	VblankFlagsMask                      = C._DRM_VBLANK_FLAGS_MASK
	VblankTypesMask                      = C._DRM_VBLANK_TYPES_MASK
	VblankHighCrtcMask                   = C._DRM_VBLANK_HIGH_CRTC_MASK
	VblankHighCrtcShift                  = C._DRM_VBLANK_HIGH_CRTC_SHIFT
	VblankNextonmiss                     = C._DRM_VBLANK_NEXTONMISS
	DmaBufSyncRead                       = C.DMA_BUF_SYNC_READ
	DmaBufSyncWrite                      = C.DMA_BUF_SYNC_WRITE
	DmaBufSyncEnd                        = C.DMA_BUF_SYNC_END
)
