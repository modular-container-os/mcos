/* "Boot from hard disk" for the installer medium's systemd-boot menu:
 * start the boot loader of the first non-removable disk. Returns to the menu
 * if none is found. */

#include <efi.h>
#include <efilib.h>

/* Spelled out so we don't depend on gnu-efi's changing GUID symbol names */
static EFI_GUID simple_fs_guid = { 0x964e5b22, 0x6459, 0x11d2, { 0x8e, 0x39, 0x00, 0xa0, 0xc9, 0x69, 0x72, 0x3b } };
static EFI_GUID block_io_guid = { 0x964e5b21, 0x6459, 0x11d2, { 0x8e, 0x39, 0x00, 0xa0, 0xc9, 0x69, 0x72, 0x3b } };
static EFI_GUID loaded_image_guid = { 0x5b1b31a1, 0x9562, 0x11d2, { 0x8e, 0x3f, 0x00, 0xa0, 0xc9, 0x69, 0x72, 0x3b } };

/* systemd-boot/stub only set these if unset, so the medium's values would stick
 * and point the installed system's initrd at the installer medium (wrong root
 * disk). Clear them before starting the disk's boot loader. */
static EFI_GUID loader_guid = { 0x4a67b082, 0x0a4c, 0x41cf, { 0xb6, 0xc7, 0x44, 0x0b, 0x29, 0xbb, 0x8c, 0x4f } };
static CHAR16 *loader_vars[] = {
        L"LoaderDevicePartUUID",
        L"LoaderDeviceURL",
        L"LoaderImageIdentifier",
};

static CHAR16 *loaders[] = {
        L"\\EFI\\BOOT\\BOOTX64.EFI",
        L"\\EFI\\systemd\\systemd-bootx64.efi",
        L"\\EFI\\Microsoft\\Boot\\bootmgfw.efi",
};

EFI_STATUS EFIAPI efi_main(EFI_HANDLE image, EFI_SYSTEM_TABLE *systab) {
        EFI_LOADED_IMAGE *loaded_image = NULL;
        EFI_HANDLE *handles = NULL;
        UINTN n_handles = 0;
        EFI_STATUS err;

        InitializeLib(image, systab);

        err = uefi_call_wrapper(BS->HandleProtocol, 3, image, &loaded_image_guid, (void **) &loaded_image);
        if (EFI_ERROR(err))
                return err;

        err = uefi_call_wrapper(BS->LocateHandleBuffer, 5, ByProtocol, &simple_fs_guid, NULL, &n_handles, &handles);
        if (EFI_ERROR(err))
                n_handles = 0;

        for (UINTN i = 0; i < n_handles; i++) {
                EFI_BLOCK_IO *block_io = NULL;

                /* Skip the installer medium itself and any other CD/USB media */
                if (handles[i] == loaded_image->DeviceHandle)
                        continue;
                err = uefi_call_wrapper(BS->HandleProtocol, 3, handles[i], &block_io_guid, (void **) &block_io);
                if (!EFI_ERROR(err) && block_io->Media->RemovableMedia)
                        continue;

                for (UINTN j = 0; j < sizeof(loaders) / sizeof(loaders[0]); j++) {
                        EFI_DEVICE_PATH *path = FileDevicePath(handles[i], loaders[j]);
                        EFI_HANDLE child;

                        if (!path)
                                continue;
                        err = uefi_call_wrapper(BS->LoadImage, 6, FALSE, image, path, NULL, 0, &child);
                        FreePool(path);
                        if (EFI_ERROR(err))
                                continue;

                        Print(L"Starting %s from hard disk...\n", loaders[j]);
                        FreePool(handles);
                        for (UINTN k = 0; k < sizeof(loader_vars) / sizeof(loader_vars[0]); k++)
                                (void) uefi_call_wrapper(RT->SetVariable, 5, loader_vars[k], &loader_guid, 0, 0, NULL);
                        return uefi_call_wrapper(BS->StartImage, 3, child, NULL, NULL);
                }
        }

        if (handles)
                FreePool(handles);

        Print(L"No bootable hard disk found.\n");
        uefi_call_wrapper(BS->Stall, 1, 3 * 1000 * 1000);
        return EFI_NOT_FOUND;
}
